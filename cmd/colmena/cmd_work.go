package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/EfraHdz-git/colmena/internal/brief"
	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/connectors/denue"
	"github.com/EfraHdz-git/colmena/internal/connectors/places"
	"github.com/EfraHdz-git/colmena/internal/connectors/siged"
	"github.com/EfraHdz-git/colmena/internal/connectors/web"
	"github.com/EfraHdz-git/colmena/internal/discover"
	"github.com/EfraHdz-git/colmena/internal/enrich"
	"github.com/EfraHdz-git/colmena/internal/jobs"
	"github.com/EfraHdz-git/colmena/internal/llm"
)

// deps are the clients a worker needs.
type deps struct {
	db    *sql.DB
	dc    *denue.Client
	sc    *siged.Client
	pc    *places.Client
	gov   budget.Governor
	web   enrich.WebsiteDeps
	brief brief.Deps
}

// workKinds are the job kinds this worker handles.
var workKinds = []string{discover.Kind, discover.KindSIGED, enrich.KindPlaces, enrich.KindWebsite, brief.Kind}

// tally counts job outcomes across workers.
type tally struct {
	mu sync.Mutex
	n  map[string]int
}

func (t *tally) add(k string) { t.mu.Lock(); t.n[k]++; t.mu.Unlock() }

// runJob dispatches a leased job to its handler. It returns a label, a short
// summary (empty for jobs that are tallied instead of printed) and an error.
func runJob(ctx context.Context, d deps, j jobs.Job, t *tally) (string, string, error) {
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
			t.add("places " + string(out))
		}
		return "places " + p.AccountID, "", err
	case enrich.KindWebsite:
		var p enrich.WebsitePayload
		if err := j.Decode(&p); err != nil {
			return "", "", err
		}
		out, err := enrich.HandleWebsite(ctx, d.web, p)
		if err == nil {
			t.add("website " + out)
		}
		return "website " + p.AccountID, "", err
	case brief.Kind:
		var p brief.Payload
		if err := j.Decode(&p); err != nil {
			return "", "", err
		}
		out, err := brief.Handle(ctx, d.brief, p)
		if err == nil {
			t.add("brief " + out)
		}
		return "brief " + p.AccountID, "", err
	}
	return "", "", fmt.Errorf("no handler for job kind %q", j.Kind)
}

func summary(r discover.Result) string {
	return fmt.Sprintf("fetched %d, new %d, merged %d, known %d", r.Fetched, r.New, r.Merged, r.Known)
}

func cmdWork(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("work", flag.ContinueOnError)
	workers := fs.Int("workers", 1, "parallel workers leasing from the same queue")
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
	q := jobs.Queue{DB: db}
	gov := budget.Governor{DB: db,
		Caps: map[string]int{
			enrich.Provider:      cfg.PlacesMonthlyCap,
			enrich.ModelProvider: cfg.ModelMonthlyCap,
		},
		Prices: map[string]float64{places.SKU: 0.035}}
	model := llm.New(ctx, cfg.AWSRegion, cfg.Model)
	product, _ := os.ReadFile(cfg.ProductContext) // optional until brief jobs run
	lint, _ := brief.LoadLint(cfg.ClaimsLint)     // brief jobs refuse to run without it
	d := deps{
		db: db, dc: denue.New(cfg.DenueToken), sc: siged.New(), pc: places.New(cfg.GooglePlacesKey), gov: gov,
		web:   enrich.WebsiteDeps{DB: db, Crawler: web.New(), Model: model, Gov: gov},
		brief: brief.Deps{DB: db, Model: model, Gov: gov, Product: string(product), Lint: lint},
	}
	host, _ := os.Hostname()
	t := &tally{n: map[string]int{}}
	stop := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex

	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			name := fmt.Sprintf("%s:%d:%d", host, os.Getpid(), w)
			for ctx.Err() == nil {
				select {
				case <-stop:
					return
				default:
				}
				j, err := q.Lease(ctx, name, 10*time.Minute, workKinds...)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				if j == nil {
					return
				}
				label, sum, err := runJob(ctx, d, *j, t)
				if err != nil {
					fmt.Printf("job %d %s: failed (attempt %d): %v\n", j.ID, label, j.Attempts, err)
					_ = q.Fail(ctx, *j, err)
					if errors.Is(err, budget.ErrCapReached) {
						once.Do(func() {
							fmt.Println("stopping: monthly budget cap reached; remaining jobs stay queued")
							close(stop)
						})
					}
					continue
				}
				if err := q.Complete(ctx, j.ID); err != nil {
					fmt.Printf("job %d: complete failed: %v\n", j.ID, err)
				}
				if sum != "" {
					fmt.Printf("job %d %s: %s\n", j.ID, label, sum)
					time.Sleep(500 * time.Millisecond) // be polite to public APIs
				}
			}
		}(w)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}

	if len(t.n) > 0 {
		names := make([]string, 0, len(t.n))
		for k := range t.n {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			fmt.Printf("  %-22s %d\n", k, t.n[k])
		}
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
