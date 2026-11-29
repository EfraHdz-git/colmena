package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/connectors/denue"
	"github.com/EfraHdz-git/colmena/internal/connectors/siged"
	"github.com/EfraHdz-git/colmena/internal/discover"
	"github.com/EfraHdz-git/colmena/internal/jobs"
)

func cmdDiscover(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: colmena discover <segment>")
	}
	seg, ok := discover.Segments[args[0]]
	if !ok {
		names := make([]string, 0, len(discover.Segments))
		for n := range discover.Segments {
			names = append(names, n)
		}
		sort.Strings(names)
		return fmt.Errorf("unknown segment %q (known: %s)", args[0], strings.Join(names, ", "))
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
	q := jobs.Queue{DB: db}
	day := time.Now().UTC().Format("2006-01-02")
	created := 0
	for _, class := range seg.Classes {
		for _, mun := range discover.Metro {
			p := discover.Payload{Segment: seg.Name, State: discover.JalState, Municipality: mun, Class: class}
			key := fmt.Sprintf("%s:%s:%s%s:%s", discover.Kind, class, p.State, mun, day)
			ok, err := q.Enqueue(ctx, discover.Kind, key, p)
			if err != nil {
				return err
			}
			if ok {
				created++
			}
		}
	}
	if seg.Name == "school_k6" {
		// SEP enrollment for every school; joins DENUE accounts or adds new ones.
		for _, level := range []string{siged.Preescolar, siged.Primaria} {
			for _, mun := range discover.Metro {
				p := discover.SIGEDPayload{Segment: seg.Name, State: discover.JalState, Municipality: mun, Level: level}
				key := fmt.Sprintf("%s:%s:%s%s:%s", discover.KindSIGED, level, p.State, mun, day)
				ok, err := q.Enqueue(ctx, discover.KindSIGED, key, p)
				if err != nil {
					return err
				}
				if ok {
					created++
				}
			}
		}
	}
	fmt.Printf("enqueued %d discovery jobs for %s (already queued today are skipped)\n", created, seg.Name)
	return nil
}

// runJob dispatches a leased job to its handler.
func runJob(ctx context.Context, db *sql.DB, dc *denue.Client, sc *siged.Client, j jobs.Job) (string, discover.Result, error) {
	switch j.Kind {
	case discover.Kind:
		var p discover.Payload
		if err := j.Decode(&p); err != nil {
			return "", discover.Result{}, err
		}
		res, err := discover.Handle(ctx, db, dc, p)
		return fmt.Sprintf("denue %s %s%s", p.Class, p.State, p.Municipality), res, err
	case discover.KindSIGED:
		var p discover.SIGEDPayload
		if err := j.Decode(&p); err != nil {
			return "", discover.Result{}, err
		}
		res, err := discover.HandleSIGED(ctx, db, sc, p)
		return fmt.Sprintf("siged level %s %s%s", p.Level, p.State, p.Municipality), res, err
	}
	return "", discover.Result{}, fmt.Errorf("no handler for job kind %q", j.Kind)
}

func cmdWork(ctx context.Context) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	q := jobs.Queue{DB: db}
	dc, sc := denue.New(cfg.DenueToken), siged.New()
	host, _ := os.Hostname()
	worker := fmt.Sprintf("%s:%d", host, os.Getpid())

	for ctx.Err() == nil {
		j, err := q.Lease(ctx, worker, 10*time.Minute, discover.Kind, discover.KindSIGED)
		if err != nil {
			return err
		}
		if j == nil {
			break
		}
		label, res, err := runJob(ctx, db, dc, sc, *j)
		if err != nil {
			fmt.Printf("job %d %s: failed (attempt %d): %v\n", j.ID, label, j.Attempts, err)
			if ferr := q.Fail(ctx, *j, err); ferr != nil {
				return ferr
			}
			continue
		}
		if err := q.Complete(ctx, j.ID); err != nil {
			return err
		}
		fmt.Printf("job %d %s: fetched %d, new %d, merged %d, known %d\n",
			j.ID, label, res.Fetched, res.New, res.Merged, res.Known)
		time.Sleep(500 * time.Millisecond) // be polite to public APIs
	}
	counts, err := q.Counts(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("queue: %v\n", counts)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, seg := range discover.Segments {
		n, err := discover.Dedupe(ctx, db, seg.Name)
		if err != nil {
			return err
		}
		if n > 0 {
			fmt.Printf("dedupe %s: merged %d accounts into their campus\n", seg.Name, n)
		}
	}
	return nil
}

func cmdAudit(ctx context.Context, args []string) error {
	if len(args) != 1 || args[0] != "verify" {
		return errors.New("usage: colmena audit verify")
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
	n, err := audit.Verify(ctx, db)
	if err != nil {
		return err
	}
	fmt.Printf("audit chain intact: %d events\n", n)
	return nil
}
