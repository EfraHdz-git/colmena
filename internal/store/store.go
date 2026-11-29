// Package store opens the SQL Server database and applies embedded migrations.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"net/url"
	"sort"
	"strings"

	_ "github.com/microsoft/go-mssqldb" // registers the "sqlserver" driver
)

//go:embed migrations/*.sql
var migrations embed.FS

// DSN builds a connection string. With no user, the driver uses Windows
// integrated authentication on Windows.
func DSN(server, database string) string {
	q := url.Values{}
	q.Set("database", database)
	q.Set("encrypt", "disable")
	return (&url.URL{Scheme: "sqlserver", Host: server, RawQuery: q.Encode()}).String()
}

// Open connects to the named database and verifies the connection.
func Open(ctx context.Context, server, database string) (*sql.DB, error) {
	db, err := sql.Open("sqlserver", DSN(server, database))
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect %s/%s: %w", server, database, err)
	}
	return db, nil
}

// EnsureDatabase creates the database if it does not exist.
func EnsureDatabase(ctx context.Context, server, database string) error {
	if strings.ContainsAny(database, "[]';") {
		return fmt.Errorf("invalid database name %q", database)
	}
	master, err := Open(ctx, server, "master")
	if err != nil {
		return err
	}
	defer master.Close()
	_, err = master.ExecContext(ctx, fmt.Sprintf(
		"IF DB_ID(N'%s') IS NULL CREATE DATABASE [%s]", database, database))
	return err
}

// Migrate applies every embedded migration not yet recorded, in file-name order.
// It returns the names of the migrations it applied.
func Migrate(ctx context.Context, db *sql.DB) ([]string, error) {
	if _, err := db.ExecContext(ctx, `
IF OBJECT_ID(N'schema_migrations') IS NULL
CREATE TABLE schema_migrations (
    name NVARCHAR(200) NOT NULL PRIMARY KEY,
    applied_at DATETIME2 NOT NULL DEFAULT SYSUTCDATETIME()
)`); err != nil {
		return nil, err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)

	var applied []string
	for _, name := range names {
		var n int
		if err := db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM schema_migrations WHERE name = @p1", name).Scan(&n); err != nil {
			return applied, err
		}
		if n > 0 {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return applied, err
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO schema_migrations (name) VALUES (@p1)", name); err != nil {
			tx.Rollback()
			return applied, err
		}
		if err := tx.Commit(); err != nil {
			return applied, err
		}
		applied = append(applied, name)
	}
	return applied, nil
}
