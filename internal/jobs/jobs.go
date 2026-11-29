// Package jobs is a leased job queue stored in SQL Server. Workers lease one job
// at a time; an expired lease returns the job to the queue. The idempotency key
// makes enqueueing the same work twice a no-op.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Job is a leased unit of work.
type Job struct {
	ID          int64
	Kind        string
	Payload     []byte
	Attempts    int
	MaxAttempts int
}

// Decode unmarshals the job payload into v.
func (j Job) Decode(v any) error { return json.Unmarshal(j.Payload, v) }

// Queue wraps the jobs table.
type Queue struct{ DB *sql.DB }

// Enqueue adds a job unless one with the same idempotency key exists.
// It reports whether a new job was created.
func (q Queue) Enqueue(ctx context.Context, kind, idemKey string, payload any) (bool, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	res, err := q.DB.ExecContext(ctx, `
IF NOT EXISTS (SELECT 1 FROM jobs WITH (UPDLOCK, HOLDLOCK) WHERE idem_key = @p1)
INSERT INTO jobs (kind, idem_key, payload) VALUES (@p2, @p1, @p3)`,
		idemKey, kind, string(body))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Lease claims the next ready job of the given kinds, or returns (nil, nil).
func (q Queue) Lease(ctx context.Context, worker string, leaseFor time.Duration, kinds ...string) (*Job, error) {
	if len(kinds) == 0 {
		return nil, errors.New("jobs: no kinds to lease")
	}
	args := []any{int(leaseFor.Seconds()), worker}
	ph := make([]string, len(kinds))
	for i, k := range kinds {
		args = append(args, k)
		ph[i] = fmt.Sprintf("@p%d", i+3)
	}
	query := `
WITH next AS (
    SELECT TOP (1) * FROM jobs WITH (UPDLOCK, READPAST, ROWLOCK)
    WHERE kind IN (` + strings.Join(ph, ",") + `)
      AND ((status = 'queued' AND run_after <= SYSUTCDATETIME())
        OR (status = 'leased' AND lease_until < SYSUTCDATETIME()))
    ORDER BY run_after, id
)
UPDATE next SET status = 'leased',
    lease_until = DATEADD(second, @p1, SYSUTCDATETIME()),
    leased_by = @p2, attempts = attempts + 1, updated_at = SYSUTCDATETIME()
OUTPUT inserted.id, inserted.kind, inserted.payload, inserted.attempts, inserted.max_attempts;`
	var j Job
	var payload string
	err := q.DB.QueryRowContext(ctx, query, args...).
		Scan(&j.ID, &j.Kind, &payload, &j.Attempts, &j.MaxAttempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j.Payload = []byte(payload)
	return &j, nil
}

// Complete marks a job done.
func (q Queue) Complete(ctx context.Context, id int64) error {
	_, err := q.DB.ExecContext(ctx, `
UPDATE jobs SET status = 'done', lease_until = NULL, last_error = NULL,
    updated_at = SYSUTCDATETIME() WHERE id = @p1`, id)
	return err
}

// Fail records an error. The job is retried with exponential backoff, or marked
// dead once it reaches its maximum attempts.
func (q Queue) Fail(ctx context.Context, j Job, cause error) error {
	msg := cause.Error()
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	if j.Attempts >= j.MaxAttempts {
		_, err := q.DB.ExecContext(ctx, `
UPDATE jobs SET status = 'dead', lease_until = NULL, last_error = @p2,
    updated_at = SYSUTCDATETIME() WHERE id = @p1`, j.ID, msg)
		return err
	}
	_, err := q.DB.ExecContext(ctx, `
UPDATE jobs SET status = 'queued', lease_until = NULL, last_error = @p2,
    run_after = DATEADD(second, @p3, SYSUTCDATETIME()),
    updated_at = SYSUTCDATETIME() WHERE id = @p1`, j.ID, msg, int(Backoff(j.Attempts).Seconds()))
	return err
}

// Backoff is the wait before retry n (1-based): 30s, 60s, 120s ... capped at 1h.
func Backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := 30 * time.Second << (attempt - 1)
	if d > time.Hour || d <= 0 {
		return time.Hour
	}
	return d
}

// Counts returns the number of jobs per status.
func (q Queue) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := q.DB.QueryContext(ctx, "SELECT status, COUNT(*) FROM jobs GROUP BY status")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}
