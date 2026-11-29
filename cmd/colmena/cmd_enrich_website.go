package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/enrich"
	"github.com/EfraHdz-git/colmena/internal/jobs"
)

// enqueueWebsite enqueues crawl + extraction for school accounts with a website.
func enqueueWebsite(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("enrich website", flag.ContinueOnError)
	minS := fs.Int("min-students", 150, "smallest enrollment to enrich")
	maxS := fs.Int("max-students", 1000, "largest enrollment to enrich")
	limit := fs.Int("limit", 300, "maximum accounts to enqueue")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()

	gov := budget.Governor{DB: db, Caps: map[string]int{enrich.ModelProvider: cfg.ModelMonthlyCap}}
	used, err := gov.Used(ctx, enrich.ModelProvider)
	if err != nil {
		return err
	}
	if left := cfg.ModelMonthlyCap - used; *limit > left {
		*limit = left
	}
	if *limit <= 0 {
		return fmt.Errorf("model monthly cap reached (%d of %d)", used, cfg.ModelMonthlyCap)
	}

	rows, err := db.QueryContext(ctx, `
SELECT TOP (@p3) LOWER(CONVERT(NVARCHAR(36), id)) FROM accounts
WHERE segment = 'school_k6' AND students BETWEEN @p1 AND @p2
  AND website IS NOT NULL AND website_checked_at IS NULL
  AND ISNULL(business_status, 'OPERATIONAL') = 'OPERATIONAL'
ORDER BY students DESC`, *minS, *maxS, *limit)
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
	if err := rows.Err(); err != nil {
		return err
	}

	q := jobs.Queue{DB: db}
	month := time.Now().UTC().Format("2006-01")
	created := 0
	for _, id := range ids {
		ok, err := q.Enqueue(ctx, enrich.KindWebsite, enrich.KindWebsite+":"+id+":"+month,
			enrich.WebsitePayload{AccountID: id})
		if err != nil {
			return err
		}
		if ok {
			created++
		}
	}
	fmt.Printf("enqueued %d website jobs (students %d-%d); model budget this month: %d used of %d\n",
		created, *minS, *maxS, used, cfg.ModelMonthlyCap)
	return nil
}
