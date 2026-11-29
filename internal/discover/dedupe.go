package discover

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"

	"github.com/EfraHdz-git/colmena/internal/audit"
)

// MergeRadiusMeters is the maximum distance between two records of one campus.
const MergeRadiusMeters = 40.0

// genericWords never count as a name match on their own.
var genericWords = map[string]bool{
	"PREESCOLAR": true, "PRESCOLAR": true, "PRIMARIA": true, "SECUNDARIA": true, "COLEGIO": true,
	"ESCUELA": true, "INSTITUTO": true, "CENTRO": true, "EDUCATIVO": true, "EDUCATIVA": true,
	"JARDIN": true, "NINOS": true, "KINDER": true, "KINDERGARTEN": true, "ESTANCIA": true,
	"INFANTIL": true, "BILINGUE": true, "PARTICULAR": true, "PRIVADA": true, "ACADEMIA": true,
	"MATERNAL": true, "GUARDERIA": true, "SCHOOL": true, "COLLEGE": true, "TURNO": true,
	"MATUTINO": true, "VESPERTINO": true, "THE": true, "AND": true, "DEL": true, "LAS": true,
	"LOS": true, "PARA": true, "SAN": true, "SANTA": true, "GUADALAJARA": true, "ZAPOPAN": true,
}

type candidate struct {
	id, name, levels string
	lat, lng         float64
	staff            int
}

// SameCampus reports whether two named points are one campus: close enough and
// sharing a distinctive name word (allowing one-letter typos).
func SameCampus(nameA string, latA, lngA float64, nameB string, latB, lngB float64) bool {
	return SameCampusWithin(MergeRadiusMeters, nameA, latA, lngA, nameB, latB, lngB)
}

// SameCampusWithin is SameCampus with an explicit radius. Joins across sources
// use a wider radius because each source geocodes the same campus differently.
func SameCampusWithin(radius float64, nameA string, latA, lngA float64, nameB string, latB, lngB float64) bool {
	if Distance(latA, lngA, latB, lngB) > radius {
		return false
	}
	for _, a := range distinctive(nameA) {
		for _, b := range distinctive(nameB) {
			if a == b || (len(a) >= 5 && len(b) >= 5 && editDistance(a, b) <= 1) {
				return true
			}
		}
	}
	return false
}

// Dedupe merges accounts of one segment that SameCampus identifies as one
// campus. The account with more staff (then the older one) survives. It returns
// the number of accounts merged away.
func Dedupe(ctx context.Context, db *sql.DB, segment string) (int, error) {
	rows, err := db.QueryContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), id)), name, ISNULL(levels, ''),
       CAST(latitude AS FLOAT), CAST(longitude AS FLOAT), ISNULL(staff_max, 0)
FROM accounts WHERE segment = @p1 AND latitude IS NOT NULL AND longitude IS NOT NULL
ORDER BY created_at, id`, segment)
	if err != nil {
		return 0, err
	}
	var cs []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.name, &c.levels, &c.lat, &c.lng, &c.staff); err != nil {
			rows.Close()
			return 0, err
		}
		cs = append(cs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	gone := map[string]bool{}
	merged := 0
	for i := range cs {
		if gone[cs[i].id] {
			continue
		}
		for j := i + 1; j < len(cs); j++ {
			if gone[cs[j].id] || !SameCampus(cs[i].name, cs[i].lat, cs[i].lng, cs[j].name, cs[j].lat, cs[j].lng) {
				continue
			}
			keep, drop := &cs[i], &cs[j]
			if drop.staff > keep.staff {
				keep, drop = drop, keep
			}
			if err := mergeInto(ctx, db, keep, drop); err != nil {
				return merged, err
			}
			gone[drop.id] = true
			merged++
			if keep != &cs[i] {
				break // cs[i] was merged away
			}
		}
	}
	return merged, nil
}

func mergeInto(ctx context.Context, db *sql.DB, keep, drop *candidate) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keep.levels = unionLevels(keep.levels, drop.levels)
	if drop.staff > keep.staff {
		keep.staff = drop.staff
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE k SET levels = @p3, staff_max = @p4,
    phone = COALESCE(k.phone, d.phone), email = COALESCE(k.email, d.email),
    website = COALESCE(k.website, d.website), updated_at = SYSUTCDATETIME()
FROM accounts k CROSS JOIN accounts d WHERE k.id = @p1 AND d.id = @p2`,
		keep.id, drop.id, keep.levels, keep.staff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE source_records SET account_id = @p1 WHERE account_id = @p2", keep.id, drop.id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM accounts WHERE id = @p1", drop.id); err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, "account.merged", keep.id, map[string]any{
		"merged_id": drop.id, "merged_name": drop.name, "rule": "same_campus",
		"radius_m": MergeRadiusMeters}); err != nil {
		return err
	}
	return tx.Commit()
}

func unionLevels(a, b string) string {
	set := map[string]bool{}
	for _, l := range strings.Split(a+","+b, ",") {
		if l = strings.TrimSpace(l); l != "" {
			set[l] = true
		}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func distinctive(name string) []string {
	var out []string
	for _, w := range strings.Fields(normalizeKeepSpaces(name)) {
		if len(w) >= 4 && !genericWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// Distance is the great-circle distance in meters.
func Distance(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
