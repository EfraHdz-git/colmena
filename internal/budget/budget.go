// Package budget enforces per-provider monthly call caps using the api_usage
// ledger. A call is allowed only if the month's count is below the cap; every
// call, successful or not, is recorded.
package budget

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrCapReached means the provider's monthly cap is used up; jobs should defer.
var ErrCapReached = errors.New("budget: monthly cap reached")

// Governor checks and records paid calls.
type Governor struct {
	DB *sql.DB
	// Caps maps provider to the maximum calls per calendar month (UTC).
	Caps map[string]int
	// Prices maps SKU to estimated USD per call, recorded with each call.
	Prices map[string]float64
}

// Used returns this month's call count for a provider.
func (g Governor) Used(ctx context.Context, provider string) (int, error) {
	var n int
	err := g.DB.QueryRowContext(ctx, `
SELECT COUNT(*) FROM api_usage
WHERE provider = @p1 AND at >= DATEFROMPARTS(YEAR(SYSUTCDATETIME()), MONTH(SYSUTCDATETIME()), 1)`,
		provider).Scan(&n)
	return n, err
}

// Allow returns ErrCapReached when the provider has no calls left this month.
func (g Governor) Allow(ctx context.Context, provider string) error {
	limit, ok := g.Caps[provider]
	if !ok {
		return fmt.Errorf("budget: no cap configured for %s", provider)
	}
	used, err := g.Used(ctx, provider)
	if err != nil {
		return err
	}
	if used >= limit {
		return fmt.Errorf("%w (%s: %d of %d)", ErrCapReached, provider, used, limit)
	}
	return nil
}

// Record writes one call to the ledger at the SKU's configured price.
func (g Governor) Record(ctx context.Context, provider, sku, accountID string, ok bool) error {
	return g.RecordCost(ctx, provider, sku, accountID, ok, g.Prices[sku])
}

// RecordCost writes one call with a measured cost (for token-priced calls).
func (g Governor) RecordCost(ctx context.Context, provider, sku, accountID string, ok bool, usd float64) error {
	var acct any
	if accountID != "" {
		acct = accountID
	}
	_, err := g.DB.ExecContext(ctx, `
INSERT INTO api_usage (provider, sku, account_id, ok, cost_usd) VALUES (@p1, @p2, @p3, @p4, @p5)`,
		provider, sku, acct, ok, usd)
	return err
}
