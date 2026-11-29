package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/connectors/siged"
	"github.com/EfraHdz-git/colmena/internal/state"
)

// KindSIGED is the job kind for SEP enrollment discovery.
const KindSIGED = "discover.siged"

// JoinRadiusMeters is how far a SIGED school may sit from a DENUE account and
// still be joined to it (a name match is also required).
const JoinRadiusMeters = 150.0

// SIGEDPayload is one level in one municipality (INEGI code).
type SIGEDPayload struct {
	Segment      string `json:"segment"`
	State        string `json:"state"`
	Municipality string `json:"municipality"`
	Level        string `json:"level"`
}

var sigedLevel = map[string]string{siged.Preescolar: "preescolar", siged.Primaria: "primaria"}

// HandleSIGED joins SIGED schools to accounts, creating accounts for schools
// DENUE does not list, and stores enrollment.
func HandleSIGED(ctx context.Context, db *sql.DB, client *siged.Client, p SIGEDPayload) (Result, error) {
	rows, err := client.PrivateSchools(ctx, p.State, p.Municipality, p.Level)
	if err != nil {
		return Result{}, err
	}
	schools := siged.ByCCT(rows)
	res := Result{Fetched: len(schools)}
	for _, s := range schools {
		outcome, err := upsertSIGED(ctx, db, p, s)
		if err != nil {
			return res, fmt.Errorf("cct %s: %w", s.CCT, err)
		}
		switch outcome {
		case "new":
			res.New++
		case "merged":
			res.Merged++
		default:
			res.Known++
		}
	}
	return res, nil
}

func upsertSIGED(ctx context.Context, db *sql.DB, p SIGEDPayload, s siged.School) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	level := sigedLevel[p.Level]
	raw, _ := json.Marshal(s)

	var existing sql.NullString
	err = tx.QueryRowContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), account_id)) FROM source_records
WHERE source = 'siged' AND source_key = @p1`, s.CCT).Scan(&existing)
	if err == nil && existing.Valid {
		// Known school: refresh enrollment only.
		if _, err := tx.ExecContext(ctx, `
UPDATE source_records SET students = @p2, raw = @p3, fetched_at = SYSUTCDATETIME()
WHERE source = 'siged' AND source_key = @p1`, s.CCT, s.Students, string(raw)); err != nil {
			return "", err
		}
		return "known", finishSIGED(ctx, tx, existing.String)
	}
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}

	lat, latOK := parseFloat(s.Latitude)
	lng, lngOK := parseFloat(s.Longitude)
	id, outcome := "", "new"
	if latOK && lngOK {
		id, err = nearestCampus(ctx, tx, p.Segment, s.Name, lat, lng)
		if err != nil {
			return "", err
		}
		if id != "" {
			outcome = "merged"
		}
	}

	if id == "" {
		id = newID()
		_, err = tx.ExecContext(ctx, `
INSERT INTO accounts (id, segment, campus_key, name, state, municipality, street, ext_number,
    colonia, postal_code, latitude, longitude, website, levels)
VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9, @p10, @p11, @p12, @p13, @p14)`,
			id, p.Segment, "siged:"+s.CCT, clean(s.Name), string(state.Discovered), s.Municipality,
			nullable(s.Street), nullable(s.ExtNumber), nullable(s.Colonia), nullable(s.PostalCode),
			coord(s.Latitude), coord(s.Longitude), nullable(strings.ToLower(s.Website)), level)
		if err != nil {
			return "", err
		}
		err = audit.Append(ctx, tx, "account.discovered", id, map[string]any{
			"source": "siged", "cct": s.CCT, "level": level, "segment": p.Segment})
	} else {
		_, err = tx.ExecContext(ctx, `
UPDATE accounts SET website = COALESCE(website, @p2), updated_at = SYSUTCDATETIME() WHERE id = @p1`,
			id, nullable(strings.ToLower(s.Website)))
		if err == nil {
			err = audit.Append(ctx, tx, "account.merged_source", id, map[string]any{
				"source": "siged", "cct": s.CCT, "level": level, "rule": "same_campus",
				"radius_m": JoinRadiusMeters})
		}
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO source_records (source, source_key, account_id, class_code, name, raw, students)
VALUES ('siged', @p1, @p2, @p3, @p4, @p5, @p6)`,
		s.CCT, id, level, clean(s.Name), string(raw), s.Students); err != nil {
		return "", err
	}
	if err := addLevel(ctx, tx, id, level); err != nil {
		return "", err
	}
	return outcome, finishSIGED(ctx, tx, id)
}

// nearestCampus returns the closest account in the segment that SameCampusWithin
// the join radius accepts, or "".
func nearestCampus(ctx context.Context, tx *sql.Tx, segment, name string, lat, lng float64) (string, error) {
	const box = 0.002 // about 220 m; a cheap prefilter before the exact distance
	rows, err := tx.QueryContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), id)), name, CAST(latitude AS FLOAT), CAST(longitude AS FLOAT)
FROM accounts WITH (UPDLOCK, HOLDLOCK)
WHERE segment = @p1 AND latitude BETWEEN @p2 AND @p3 AND longitude BETWEEN @p4 AND @p5`,
		segment, lat-box, lat+box, lng-box, lng+box)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	best, bestDist := "", math.MaxFloat64
	for rows.Next() {
		var id, n string
		var la, lo float64
		if err := rows.Scan(&id, &n, &la, &lo); err != nil {
			return "", err
		}
		if !SameCampusWithin(JoinRadiusMeters, name, lat, lng, n, la, lo) {
			continue
		}
		if d := Distance(lat, lng, la, lo); d < bestDist {
			best, bestDist = id, d
		}
	}
	return best, rows.Err()
}

func addLevel(ctx context.Context, tx *sql.Tx, id, level string) error {
	var levels string
	if err := tx.QueryRowContext(ctx,
		"SELECT ISNULL(levels, '') FROM accounts WHERE id = @p1", id).Scan(&levels); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE accounts SET levels = @p2 WHERE id = @p1",
		id, unionLevels(levels, level))
	return err
}

// finishSIGED recomputes the account's enrollment from all its SIGED records and commits.
func finishSIGED(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE accounts SET students = (
    SELECT SUM(students) FROM source_records WHERE account_id = @p1 AND source = 'siged'),
    updated_at = SYSUTCDATETIME()
WHERE id = @p1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func parseFloat(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil && f != 0
}
