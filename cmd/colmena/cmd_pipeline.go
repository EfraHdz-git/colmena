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
	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/connectors/denue"
	"github.com/EfraHdz-git/colmena/internal/connectors/places"
	"github.com/EfraHdz-git/colmena/internal/connectors/siged"
	"github.com/EfraHdz-git/colmena/internal/discover"
	"github.com/EfraHdz-git/colmena/internal/enrich"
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

// deps are the clients a worker needs.
type deps struct {
	db  *sql.DB
	dc  *denue.Client
	sc  *siged.Client
	pc  *places.Client
	gov budget.Governor
}

// workKinds are the job kinds this worker handles.
var workKinds = []string{discover.Kind, discover.KindSIGED, enrich.KindPlaces}

// runJob dispatches a leased job to its handler. It returns a label, a short
// summary (empty for jobs that are tallied instead of printed) and an error.
func runJob(ctx context.Context, d deps, j jobs.Job, tally map[string]int) (string, string, error) {
	switch j.Kind {
	case discover.Kind:
		var p discover.Payload
		if err := j.Decode(&p); err != nil {
			return "", "", err
		}
		res, err := discover.Handle(ctx, d.db, d.dc, p)
		return fmt.Sprintf("denue %s %s%s", p.Class, p.State, p.Municipality), summary(res), err
	case discover.KindSIGED:
		var p discover.SIGEDPayload
		if err := j.Decode(&p); err != nil {
			return "", "", err
		}
		res, err := discover.HandleSIGED(ctx, d.db, d.sc, p)
		return fmt.Sprintf("siged level %s %s%s", p.Level, p.State, p.Municipality), summary(res), err
	case enrich.KindPlaces:
		var p enrich.PlacesPayload
		if err := j.Decode(&p); err != nil {
			return "", "", err
		}
		out, err := enrich.HandlePlaces(ctx, d.db, d.pc, d.gov, p)
		if err == nil {
			tally["places "+string(out)]++
		}
		return "places " + p.AccountID, "", err
	}
	return "", "", fmt.Errorf("no handler for job kind %q", j.Kind)
}

func summary(r discover.Result) string {
	return fmt.Sprintf("fetched %d, new %d, merged %d, known %d", r.Fetched, r.New, r.Merged, r.Known)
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
	d := deps{
		db: db, dc: denue.New(cfg.DenueToken), sc: siged.New(), pc: places.New(cfg.GooglePlacesKey),
		gov: budget.Governor{DB: db,
			Caps:   map[string]int{enrich.Provider: cfg.PlacesMonthlyCap},
			Prices: map[string]float64{places.SKU: 0.035}},
	}
	host, _ := os.Hostname()
	worker := fmt.Sprintf("%s:%d", host, os.Getpid())
	tally := map[string]int{}

	for ctx.Err() == nil {
		j, err := q.Lease(ctx, worker, 10*time.Minute, workKinds...)
		if err != nil {
			return err
		}
		if j == nil {
			break
		}
		label, sum, err := runJob(ctx, d, *j, tally)
		if err != nil {
			fmt.Printf("job %d %s: failed (attempt %d): %v\n", j.ID, label, j.Attempts, err)
			if ferr := q.Fail(ctx, *j, err); ferr != nil {
				return ferr
			}
			if errors.Is(err, budget.ErrCapReached) {
				fmt.Println("stopping: monthly budget cap reached; remaining jobs stay queued")
				break
			}
			continue
		}
		if err := q.Complete(ctx, j.ID); err != nil {
			return err
		}
		if sum != "" {
			fmt.Printf("job %d %s: %s\n", j.ID, label, sum)
			time.Sleep(500 * time.Millisecond) // be polite to public APIs
		} else {
			time.Sleep(150 * time.Millisecond)
		}
	}
	if len(tally) > 0 {
		fmt.Printf("results: %v\n", tally)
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
