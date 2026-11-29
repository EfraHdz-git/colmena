package score

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/state"
)

// Summary counts the outcome of a scoring run.
type Summary struct {
	Scored, Qualified, Disqualified, BelowThreshold int
}

type row struct {
	id, current, status, levels, email string
	students                           int
	hasPhone, enrichedAll              bool
}

// Run scores every school account in the core enrollment range whose
// enrichment has been attempted, and moves each through the state machine.
func Run(ctx context.Context, db *sql.DB) (Summary, error) {
	rows, err := db.QueryContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), id)), state, ISNULL(business_status, ''), ISNULL(levels, ''),
       ISNULL(email, ''), ISNULL(students, 0),
       CASE WHEN phone IS NULL THEN 0 ELSE 1 END,
       CASE WHEN places_checked_at IS NOT NULL THEN 1 ELSE 0 END
FROM accounts
WHERE segment = 'school_k6' AND students BETWEEN 150 AND 1000`)
	if err != nil {
		return Summary{}, err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.current, &r.status, &r.levels, &r.email, &r.students,
			&r.hasPhone, &r.enrichedAll); err != nil {
			rows.Close()
			return Summary{}, err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Summary{}, err
	}

	var s Summary
	for _, r := range all {
		if !r.enrichedAll {
			continue // enrichment not attempted yet
		}
		in, err := load(ctx, db, r)
		if err != nil {
			return s, err
		}
		res := Score(in)
		if err := persist(ctx, db, r, res); err != nil {
			return s, err
		}
		s.Scored++
		switch {
		case res.Disqualified != "":
			s.Disqualified++
		case res.Total >= Threshold:
			s.Qualified++
		default:
			s.BelowThreshold++
		}
	}
	return s, nil
}

func load(ctx context.Context, db *sql.DB, r row) (Input, error) {
	in := Input{Students: r.students, BusinessStatus: r.status, HasPhone: r.hasPhone, HasEmail: r.email != ""}
	levels := map[string]bool{}
	for _, l := range strings.Split(r.levels, ",") {
		if l = strings.TrimSpace(l); l != "" {
			levels[l] = true
		}
	}
	sig, err := db.QueryContext(ctx,
		"SELECT kind, value FROM signals WHERE account_id = @p1", r.id)
	if err != nil {
		return in, err
	}
	for sig.Next() {
		var kind, value string
		if err := sig.Scan(&kind, &value); err != nil {
			sig.Close()
			return in, err
		}
		switch kind {
		case "level":
			levels[value] = true
		case "payment_method":
			in.PaymentMethods = append(in.PaymentMethods, value)
		case "existing_platform":
			in.ExistingPlatform = value
		}
	}
	sig.Close()
	for l := range levels {
		in.Levels = append(in.Levels, l)
	}

	var dm int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM contacts WHERE account_id = @p1 AND decision_maker = 1", r.id).Scan(&dm); err != nil {
		return in, err
	}
	in.HasDecisionMaker = dm > 0
	if r.email != "" {
		_ = db.QueryRowContext(ctx, `
SELECT TOP (1) ISNULL(role, '') FROM contacts WHERE account_id = @p1 AND email = @p2`,
			r.id, r.email).Scan(&in.BestEmailRole)
	}
	return in, nil
}

func persist(ctx context.Context, db *sql.DB, r row, res Result) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	detail, _ := json.Marshal(res)
	if _, err := tx.ExecContext(ctx, `
UPDATE accounts SET score = @p2, score_version = @p3, score_reason = @p4, score_detail = @p5,
    build_gap = @p6, scored_at = SYSUTCDATETIME(), updated_at = SYSUTCDATETIME() WHERE id = @p1`,
		r.id, res.Total, res.Version, res.Reason(), string(detail), res.BuildGap); err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, "account.scored", r.id, res); err != nil {
		return err
	}

	from := state.State(r.current)
	steps := []state.State{}
	if from == state.Discovered {
		steps = append(steps, state.Enriched)
	}
	if from == state.Discovered || from == state.Enriched {
		if res.Disqualified == "" && res.Total >= Threshold {
			steps = append(steps, state.Qualified)
		} else if res.Disqualified != "" {
			steps = append(steps, state.Disqualified)
		}
		// Below threshold without a hard rule stays Enriched: a better rubric or
		// new facts can qualify it later.
	}
	for _, to := range steps {
		if err := state.Check(from, to); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE accounts SET state = @p2 WHERE id = @p1", r.id, string(to)); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, "account.transition", r.id, map[string]any{
			"from": from, "to": to, "by": Version}); err != nil {
			return err
		}
		from = to
	}
	return tx.Commit()
}
