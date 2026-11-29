// Package enrich adds data from paid or slower sources to discovered accounts.
package enrich

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/connectors/places"
	"github.com/EfraHdz-git/colmena/internal/discover"
)

// KindPlaces is the job kind for Google Places enrichment.
const KindPlaces = "enrich.places"

// Provider is the budget ledger name for Google Places.
const Provider = "google_places"

// MatchRadiusMeters is how far a Places result may be from the account.
const MatchRadiusMeters = 250.0

// PlacesPayload names the account to enrich.
type PlacesPayload struct {
	AccountID string `json:"account_id"`
}

// Outcome of one enrichment.
type Outcome string

// Outcomes.
const (
	Matched   Outcome = "matched"
	NoMatch   Outcome = "no_match"
	Skipped   Outcome = "skipped"
	CapLimits Outcome = "cap_reached"
)

// HandlePlaces searches Places for the account and stores the best match. A
// result is accepted only within MatchRadiusMeters and with a shared
// distinctive name word, the same rule used to merge campuses.
func HandlePlaces(ctx context.Context, db *sql.DB, client *places.Client, gov budget.Governor, p PlacesPayload) (Outcome, error) {
	var name, colonia string
	var lat, lng float64
	var checked sql.NullTime
	err := db.QueryRowContext(ctx, `
SELECT name, ISNULL(colonia, ''), CAST(latitude AS FLOAT), CAST(longitude AS FLOAT), places_checked_at
FROM accounts WHERE id = @p1 AND latitude IS NOT NULL`, p.AccountID).
		Scan(&name, &colonia, &lat, &lng, &checked)
	if errors.Is(err, sql.ErrNoRows) || checked.Valid {
		return Skipped, nil // gone (merged away), no coordinates, or already checked
	}
	if err != nil {
		return "", err
	}
	if err := gov.Allow(ctx, Provider); err != nil {
		if errors.Is(err, budget.ErrCapReached) {
			return CapLimits, err
		}
		return "", err
	}

	text := strings.TrimSpace(name + " " + colonia + " Jalisco")
	results, callErr := client.Search(ctx, places.Query{Text: text, Latitude: lat, Longitude: lng, RadiusM: 500})
	if err := gov.Record(ctx, Provider, places.SKU, p.AccountID, callErr == nil); err != nil {
		return "", err
	}
	if callErr != nil {
		return "", callErr
	}

	best, bestDist := -1, math.MaxFloat64
	for i, r := range results {
		if !discover.SameCampusWithin(MatchRadiusMeters, name, lat, lng,
			r.DisplayName.Text, r.Location.Latitude, r.Location.Longitude) {
			continue
		}
		if d := discover.Distance(lat, lng, r.Location.Latitude, r.Location.Longitude); d < bestDist {
			best, bestDist = i, d
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	candidates := make([]string, 0, len(results))
	for _, r := range results {
		candidates = append(candidates, r.DisplayName.Text)
	}

	if best < 0 {
		if _, err := tx.ExecContext(ctx,
			"UPDATE accounts SET places_checked_at = SYSUTCDATETIME() WHERE id = @p1", p.AccountID); err != nil {
			return "", err
		}
		if err := audit.Append(ctx, tx, "account.places_no_match", p.AccountID, map[string]any{
			"query": text, "candidates": candidates, "rule": "same_campus", "radius_m": MatchRadiusMeters}); err != nil {
			return "", err
		}
		return NoMatch, tx.Commit()
	}

	r := results[best]
	if _, err := tx.ExecContext(ctx, `
UPDATE accounts SET place_id = @p2, place_name = @p3, rating = @p4, review_count = @p5,
    business_status = @p6, maps_uri = @p7,
    website = COALESCE(website, @p8), phone = COALESCE(phone, @p9),
    places_checked_at = SYSUTCDATETIME(), updated_at = SYSUTCDATETIME()
WHERE id = @p1`, p.AccountID, r.ID, r.DisplayName.Text, nullRating(r.Rating), r.RatingCount,
		nullStr(r.BusinessStatus), nullStr(r.MapsURI), nullStr(strings.ToLower(r.Website)),
		nullStr(r.Phone)); err != nil {
		return "", err
	}
	if err := audit.Append(ctx, tx, "account.places_matched", p.AccountID, map[string]any{
		"place_id": r.ID, "place_name": r.DisplayName.Text, "distance_m": math.Round(bestDist),
		"business_status": r.BusinessStatus, "has_website": r.Website != "", "has_phone": r.Phone != ""}); err != nil {
		return "", err
	}
	return Matched, tx.Commit()
}

func nullStr(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func nullRating(f float64) any {
	if f == 0 {
		return nil
	}
	return f
}
