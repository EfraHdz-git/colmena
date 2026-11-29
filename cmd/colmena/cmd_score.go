package main

import (
	"context"
	"fmt"
	"time"

	"github.com/EfraHdz-git/colmena/internal/brief"
	"github.com/EfraHdz-git/colmena/internal/jobs"
	"github.com/EfraHdz-git/colmena/internal/score"
)

// cmdScore applies the deterministic rubric to enriched school accounts.
func cmdScore(ctx context.Context) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := score.Run(ctx, db)
	if err != nil {
		return err
	}
	fmt.Printf("%s: scored %d, qualified %d (>= %d), below threshold %d, disqualified %d\n",
		score.Version, s.Scored, s.Qualified, score.Threshold, s.BelowThreshold, s.Disqualified)
	return nil
}

// cmdBrief enqueues brief jobs for every Qualified account.
func cmdBrief(ctx context.Context) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	// Qualified accounts without a brief, and briefs written by an older step version.
	rows, err := db.QueryContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), a.id)) FROM accounts a LEFT JOIN briefs b ON b.account_id = a.id
WHERE a.state = 'qualified' OR (a.state = 'brief_ready' AND ISNULL(b.step, '') <> @p1)
ORDER BY a.score DESC`, brief.Step)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	q := jobs.Queue{DB: db}
	month := time.Now().UTC().Format("2006-01")
	n := 0
	for _, id := range ids {
		ok, err := q.Enqueue(ctx, brief.Kind, brief.Step+":"+id+":"+month, brief.Payload{AccountID: id})
		if err != nil {
			return err
		}
		if ok {
			n++
		}
	}
	fmt.Printf("enqueued %d brief jobs\n", n)
	return nil
}
