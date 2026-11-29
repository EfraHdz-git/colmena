// Package audit appends hash-chained events. Each event's hash covers the
// previous hash, so any edit or deletion breaks the chain and Verify reports it.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// Genesis is the prev_hash of the first event.
const Genesis = "0000000000000000000000000000000000000000000000000000000000000000"

// Execer is satisfied by *sql.DB and *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Hash computes an event hash from its predecessor and content.
func Hash(prev, kind, accountID, data string) string {
	sum := sha256.Sum256([]byte(prev + "\x1f" + kind + "\x1f" + accountID + "\x1f" + data))
	return hex.EncodeToString(sum[:])
}

// Append writes one event. Call it inside the same transaction as the change it
// records; the UPDLOCK/HOLDLOCK read serializes writers so the chain stays linear.
func Append(ctx context.Context, ex Execer, kind, accountID string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	prev := Genesis
	err = ex.QueryRowContext(ctx,
		"SELECT TOP (1) hash FROM audit_events WITH (UPDLOCK, HOLDLOCK) ORDER BY id DESC").Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	h := Hash(prev, kind, accountID, string(body))
	var acct any
	if accountID != "" {
		acct = accountID
	}
	_, err = ex.ExecContext(ctx, `
INSERT INTO audit_events (kind, account_id, data, prev_hash, hash) VALUES (@p1, @p2, @p3, @p4, @p5)`,
		kind, acct, string(body), prev, h)
	return err
}

// Verify walks the chain in order and returns the number of events checked, or
// an error naming the first event that does not match.
func Verify(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, kind, ISNULL(LOWER(CONVERT(NVARCHAR(36), account_id)), ''), data, prev_hash, hash
FROM audit_events ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	prev, n := Genesis, 0
	for rows.Next() {
		var id int64
		var kind, acct, data, p, h string
		if err := rows.Scan(&id, &kind, &acct, &data, &p, &h); err != nil {
			return n, err
		}
		if p != prev || Hash(p, kind, acct, data) != h {
			return n, fmt.Errorf("audit: chain broken at event %d", id)
		}
		prev, n = h, n+1
	}
	return n, rows.Err()
}
