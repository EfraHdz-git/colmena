package brief

import (
	"context"
	"database/sql"
)

// loadFacts gathers the stored facts for one account: the only input the
// brief step may use.
func loadFacts(ctx context.Context, db *sql.DB, id string) (map[string]any, []map[string]string, string, string, error) {
	var name, current, mun, colonia, levels, email, phone, website, reason, gap string
	var students int
	var rating sql.NullFloat64
	var reviews sql.NullInt64
	err := db.QueryRowContext(ctx, `
SELECT name, state, municipality, ISNULL(colonia, ''), ISNULL(levels, ''), ISNULL(email, ''),
       ISNULL(phone, ''), ISNULL(website, ''), ISNULL(score_reason, ''), ISNULL(build_gap, ''),
       ISNULL(students, 0), CAST(rating AS FLOAT), review_count
FROM accounts WHERE id = @p1`, id).Scan(&name, &current, &mun, &colonia, &levels, &email,
		&phone, &website, &reason, &gap, &students, &rating, &reviews)
	if err != nil {
		return nil, nil, "", "", err
	}
	facts := map[string]any{
		"name": name, "municipality_code": mun, "colonia": colonia, "students_sep_2025_26": students,
		"levels_sep": levels, "website": website, "has_email": email != "", "has_phone": phone != "",
		"qualification": reason, "build_gap": gap,
	}
	if rating.Valid {
		facts["google_rating"] = rating.Float64
		facts["google_reviews"] = reviews.Int64
	}

	sig, err := db.QueryContext(ctx,
		"SELECT kind, value, ISNULL(evidence, '') FROM signals WHERE account_id = @p1 ORDER BY kind", id)
	if err != nil {
		return nil, nil, "", "", err
	}
	signals := []map[string]string{}
	for sig.Next() {
		var k, v, e string
		if err := sig.Scan(&k, &v, &e); err != nil {
			sig.Close()
			return nil, nil, "", "", err
		}
		s := map[string]string{"kind": k, "value": v}
		if e != "" {
			s["evidence"] = e
		}
		signals = append(signals, s)
	}
	sig.Close()
	facts["website_signals"] = signals

	cr, err := db.QueryContext(ctx, `
SELECT ISNULL(name, ''), ISNULL(role, ''), ISNULL(email, ''), decision_maker
FROM contacts WHERE account_id = @p1`, id)
	if err != nil {
		return nil, nil, "", "", err
	}
	contacts := []map[string]string{}
	for cr.Next() {
		var n, r, e string
		var dm bool
		if err := cr.Scan(&n, &r, &e, &dm); err != nil {
			cr.Close()
			return nil, nil, "", "", err
		}
		c := map[string]string{"name": n, "role": r, "email": e}
		if dm {
			c["decision_maker"] = "true"
		}
		contacts = append(contacts, c)
	}
	cr.Close()
	facts["contacts"] = contacts
	return facts, contacts, current, email, nil
}
