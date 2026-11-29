// Command colmena runs the Colmena go-to-market pipelines.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/signal"

	"github.com/EfraHdz-git/colmena/internal/config"
	"github.com/EfraHdz-git/colmena/internal/store"
	"github.com/EfraHdz-git/colmena/internal/version"
)

const usage = `colmena: deterministic orchestration for go-to-market agents

Usage:
  colmena migrate               create the database if needed and apply migrations
  colmena discover <segment>    enqueue discovery jobs (segments: schools, language, restaurants, bars)
  colmena enrich places         enqueue Google Places lookups for target schools
  colmena enrich website        enqueue website crawl + extraction for target schools
  colmena work [--workers N]    run queued jobs until the queue is empty
  colmena score                 apply the qualification rubric to enriched schools
  colmena brief                 enqueue meeting briefs for qualified schools
  colmena report sizing         accounts by segment, size band and contact coverage
  colmena report prospects      write private/prospects.md for founder review
  colmena audit verify          check the audit log hash chain
  colmena version               print the version

Settings come from the environment or private/.env:
  COLMENA_DB_SERVER (default localhost), COLMENA_DB_NAME (default Colmena), DENUE_TOKEN,
  GOOGLE_PLACES_KEY, COLMENA_PLACES_MONTHLY_CAP (default 900),
  AWS_REGION (default us-east-1), COLMENA_MODEL (default Claude Haiku 4.5 on Bedrock),
  COLMENA_MODEL_MONTHLY_CAP (default 2000 calls)
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:]))
}

func run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Print(usage)
		return 0
	}
	var err error
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("colmena", version.Version)
		return 0
	case "help", "--help", "-h":
		fmt.Print(usage)
		return 0
	case "migrate":
		err = cmdMigrate(ctx)
	case "discover":
		err = cmdDiscover(ctx, args[1:])
	case "score":
		err = cmdScore(ctx)
	case "brief":
		err = cmdBrief(ctx)
	case "enrich":
		err = cmdEnrich(ctx, args[1:])
	case "work":
		err = cmdWork(ctx, args[1:])
	case "report":
		err = cmdReport(ctx, args[1:])
	case "audit":
		err = cmdAudit(ctx, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "colmena: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "colmena:", err)
		return 1
	}
	return 0
}

func loadConfig() (config.Config, error) {
	return config.Load("private/.env")
}

func openDB(ctx context.Context, cfg config.Config) (*sql.DB, error) {
	return store.Open(ctx, cfg.DBServer, cfg.DBName)
}

func cmdMigrate(ctx context.Context) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := store.EnsureDatabase(ctx, cfg.DBServer, cfg.DBName); err != nil {
		return err
	}
	db, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	applied, err := store.Migrate(ctx, db)
	for _, name := range applied {
		fmt.Println("applied", name)
	}
	if err == nil && len(applied) == 0 {
		fmt.Println("database is up to date")
	}
	return err
}
