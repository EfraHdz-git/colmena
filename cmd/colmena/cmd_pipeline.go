package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/EfraHdz-git/colmena/internal/audit"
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
