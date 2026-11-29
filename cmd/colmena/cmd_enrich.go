package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/enrich"
	"github.com/EfraHdz-git/colmena/internal/jobs"
)

// cmdEnrich enqueues enrichment jobs for school accounts in an enrollment range.
func cmdEnrich(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "places" && args[0] != "website") {
		return errors.New("usage: colmena enrich places|website [--min-students N] [--max-students N] [--limit N]")
	}
	if args[0] == "website" {
		return enqueueWebsite(ctx, args[1:])
	}
	fs := flag.NewFlagSet("enrich places", flag.ContinueOnError)
	minS := fs.Int("min-students", 150, "smallest enrollment to enrich")
	maxS := fs.Int("max-students", 1000, "largest enrollment to enrich")
	limit := fs.Int("limit", 300, "maximum accounts to enqueue")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if cfg.GooglePlacesKey == "" {
		return errors.New("GOOGLE_PLACES_KEY is not set (environment or private/.env)")
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()

	gov := budget.Governor{DB: db, Caps: map[string]int{enrich.Provider: cfg.PlacesMonthlyCap}}
	used, err := gov.Used(ctx, enrich.Provider)
	if err != nil {
		return err
	}
	left := cfg.PlacesMonthlyCap - used
	if left <= 0 {
		return fmt.Errorf("Places monthly cap reached (%d of %d)", used, cfg.PlacesMonthlyCap)
	}
	if *limit > left {
		*limit = left
	}

	rows, err := db.QueryContext(ctx, `
SELECT TOP (@p3) LOWER(CONVERT(NVARCHAR(36), id)) FROM accounts
WHERE segment = 'school_k6' AND students BETWEEN @p1 AND @p2
  AND places_checked_at IS NULL AND latitude IS NOT NULL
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
		ok, err := q.Enqueue(ctx, enrich.KindPlaces, enrich.KindPlaces+":"+id+":"+month,
			enrich.PlacesPayload{AccountID: id})
		if err != nil {
			return err
		}
		if ok {
			created++
		}
	}
	fmt.Printf("enqueued %d Places lookups (students %d-%d); budget this month: %d used of %d\n",
		created, *minS, *maxS, used, cfg.PlacesMonthlyCap)
	return nil
}
