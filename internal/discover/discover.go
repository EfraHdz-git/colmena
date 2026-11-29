// Package discover turns DENUE records into accounts. Records at the same
// address (for example a school's preschool and primary) merge into one campus.
package discover

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/connectors/denue"
	"github.com/EfraHdz-git/colmena/internal/state"
)

// Kind is the job kind handled by Handle.
const Kind = "discover.denue"

// JalState is Jalisco's state code in DENUE.
const JalState = "14"

// Metro lists the Guadalajara metropolitan municipalities (DENUE codes).
var Metro = []string{"039", "120", "098", "101", "097", "070"}

// Segment maps a segment name to the DENUE activity classes it covers.
type Segment struct {
	Name    string
	Classes []string
}

// Segments known to the discover pipeline.
var Segments = map[string]Segment{
	"schools":     {Name: "school_k6", Classes: []string{"611111", "611121"}},
	"language":    {Name: "language_school", Classes: []string{"611631"}},
	"restaurants": {Name: "restaurant", Classes: []string{"722511"}},
	"bars":        {Name: "bar", Classes: []string{"722412"}},
}

var levelOf = map[string]string{
	"611111": "preescolar", "611121": "primaria", "611631": "idiomas",
	"722511": "restaurante", "722412": "bar",
}

// Payload is the job payload for one class in one municipality.
type Payload struct {
	Segment      string `json:"segment"`
	State        string `json:"state"`
	Municipality string `json:"municipality"`
	Class        string `json:"class"`
}

// Result summarizes one job run.
type Result struct{ Fetched, New, Merged, Known int }

// Handle fetches every record for the payload and merges it into accounts.
func Handle(ctx context.Context, db *sql.DB, client *denue.Client, p Payload) (Result, error) {
	recs, err := client.SearchAll(ctx, p.State, p.Municipality, p.Class)
	if err != nil {
		return Result{}, err
	}
	res := Result{Fetched: len(recs)}
	for _, r := range recs {
		outcome, err := upsert(ctx, db, p, r)
		if err != nil {
			return res, fmt.Errorf("record %s: %w", r.ID, err)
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

func upsert(ctx context.Context, db *sql.DB, p Payload, r denue.Record) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var seen int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM source_records WHERE source = 'denue' AND source_key = @p1", r.ID).Scan(&seen); err != nil {
		return "", err
	}
	if seen > 0 {
		return "known", tx.Commit()
	}

	key := CampusKey(r)
	level := levelOf[r.ClassID]
	staff := denue.StaffMax(r.Stratum)
	var id, levels string
	var staffMax sql.NullInt64
	err = tx.QueryRowContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), id)), ISNULL(levels, ''), staff_max
FROM accounts WITH (UPDLOCK, HOLDLOCK) WHERE segment = @p1 AND campus_key = @p2`,
		p.Segment, key).Scan(&id, &levels, &staffMax)

	outcome := "merged"
	switch {
	case errors.Is(err, sql.ErrNoRows):
		outcome = "new"
		id = newID()
		_, err = tx.ExecContext(ctx, `
INSERT INTO accounts (id, segment, campus_key, name, legal_name, state, municipality, street,
    ext_number, colonia, postal_code, latitude, longitude, phone, email, website, staff_max, levels)
VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9, @p10, @p11, @p12, @p13, @p14, @p15, @p16, @p17, @p18)`,
			id, p.Segment, key, clean(r.Name), nullable(r.LegalName), string(state.Discovered),
			p.Municipality, nullable(r.Street), nullable(r.ExtNumber), nullable(r.Colonia),
			nullable(r.PostalCode), coord(r.Latitude), coord(r.Longitude), nullable(r.Phone),
			nullable(strings.ToLower(r.Email)), nullable(strings.ToLower(r.Website)), staff, level)
		if err != nil {
			return "", err
		}
		err = audit.Append(ctx, tx, "account.discovered", id, map[string]any{
			"source": "denue", "denue_id": r.ID, "class": r.ClassID, "segment": p.Segment})
	case err == nil:
		if !strings.Contains(levels, level) {
			levels = strings.Trim(levels+","+level, ",")
		}
		if int64(staff) < staffMax.Int64 {
			staff = int(staffMax.Int64)
		}
		_, err = tx.ExecContext(ctx, `
UPDATE accounts SET levels = @p2, staff_max = @p3,
    phone = COALESCE(phone, @p4), email = COALESCE(email, @p5), website = COALESCE(website, @p6),
    updated_at = SYSUTCDATETIME()
WHERE id = @p1`, id, levels, staff, nullable(r.Phone),
			nullable(strings.ToLower(r.Email)), nullable(strings.ToLower(r.Website)))
		if err == nil {
			err = audit.Append(ctx, tx, "account.merged_source", id, map[string]any{
				"source": "denue", "denue_id": r.ID, "class": r.ClassID})
		}
	}
	if err != nil {
		return "", err
	}

	raw, _ := json.Marshal(r)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO source_records (source, source_key, account_id, class_code, name, raw)
VALUES ('denue', @p1, @p2, @p3, @p4, @p5)`, r.ID, id, r.ClassID, clean(r.Name), string(raw)); err != nil {
		return "", err
	}
	return outcome, tx.Commit()
}

// CampusKey identifies a physical location: normalized street, exterior number
// and postal code. Records without a usable address get a key of their own.
func CampusKey(r denue.Record) string {
	street, num := normalize(r.Street), normalize(r.ExtNumber)
	if street == "" || num == "" || num == "SN" || num == "0" {
		return "denue:" + r.ID
	}
	return street + "|" + num + "|" + strings.TrimSpace(r.PostalCode)
}

var stripMarks = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

func normalize(s string) string {
	s, _, _ = transform.String(stripMarks, strings.ToUpper(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeKeepSpaces uppercases, strips accents and keeps letters, digits and
// single spaces between words.
func normalizeKeepSpaces(s string) string {
	s, _, _ = transform.String(stripMarks, strings.ToUpper(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

func nullable(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

func coord(s string) any {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return f
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
