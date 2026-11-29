package enrich

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/connectors/web"
	"github.com/EfraHdz-git/colmena/internal/llm"
	"github.com/EfraHdz-git/colmena/internal/state"
)

// KindWebsite is the job kind for website crawl + extraction.
const KindWebsite = "enrich.website"

// ModelProvider is the budget ledger name for Bedrock model calls.
const ModelProvider = "bedrock"

// StepName versions the extraction step; it is recorded with every model call.
const StepName = "extract.school_website.v1"

// maxModelInput caps the text sent to the model (characters, roughly 4 per token).
const maxModelInput = 40_000

// WebsitePayload names the account to crawl.
type WebsitePayload struct {
	AccountID string `json:"account_id"`
}

// WebsiteDeps are the clients the step needs.
type WebsiteDeps struct {
	DB      *sql.DB
	Crawler *web.Crawler
	Model   *llm.Client
	Gov     budget.Governor
}

// HandleWebsite crawls the account's website, extracts facts with the model,
// verifies them against the text, and stores contacts and signals.
func HandleWebsite(ctx context.Context, d WebsiteDeps, p WebsitePayload) (string, error) {
	var site, current string
	var checked sql.NullTime
	err := d.DB.QueryRowContext(ctx, `
SELECT ISNULL(website, ''), state, website_checked_at FROM accounts WHERE id = @p1`, p.AccountID).
		Scan(&site, &current, &checked)
	if errors.Is(err, sql.ErrNoRows) || checked.Valid || site == "" {
		return "skipped", nil
	}
	if err != nil {
		return "", err
	}

	crawled, cerr := d.Crawler.Crawl(ctx, site)
	if cerr != nil || len(crawled.Pages) == 0 {
		msg := "no pages"
		if cerr != nil {
			msg = cerr.Error()
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		_, err := d.DB.ExecContext(ctx, `
UPDATE accounts SET website_checked_at = SYSUTCDATETIME(), website_error = @p2 WHERE id = @p1`, p.AccountID, msg)
		return "unreachable", err
	}

	var b strings.Builder
	for _, pg := range crawled.Pages {
		fmt.Fprintf(&b, "=== %s\n%s\n\n", pg.URL, pg.Text)
	}
	text := b.String()
	if len(text) > maxModelInput {
		text = text[:maxModelInput]
	}

	if err := d.Gov.Allow(ctx, ModelProvider); err != nil {
		return "", err
	}
	raw, call, merr := d.Model.Extract(ctx, websiteSystem, text, websiteTool, 2048)
	if rerr := d.Gov.RecordCost(ctx, ModelProvider, StepName, p.AccountID, merr == nil, call.CostUSD); rerr != nil {
		return "", rerr
	}
	if merr != nil {
		return "", merr
	}
	var f facts
	if err := json.Unmarshal(raw, &f); err != nil {
		return "", fmt.Errorf("decode tool input: %w", err)
	}
	v := Verify(f, text, crawled.Emails)
	return "enriched", save(ctx, d.DB, p.AccountID, current, crawled, v, call)
}

func save(ctx context.Context, db *sql.DB, id, current string, site *web.Site, v Verified, call llm.Call) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, e := range v.Emails {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO contacts (account_id, role, email, source, source_url) VALUES (@p1, @p2, @p3, 'website', @p4)`,
			id, e.Role, e.Address, site.Root); err != nil {
			return err
		}
	}
	for _, pr := range v.People {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO contacts (account_id, name, role, decision_maker, source, source_url)
VALUES (@p1, @p2, @p3, @p4, 'website', @p5)`, id, pr.Name, pr.Role, pr.DecisionMaker, site.Root); err != nil {
			return err
		}
	}
	add := func(kind, value, evidence string) error {
		if strings.TrimSpace(value) == "" {
			return nil
		}
		var ev any
		if evidence != "" {
			ev = evidence
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO signals (account_id, kind, value, evidence, source) VALUES (@p1, @p2, @p3, @p4, 'website')`,
			id, kind, value, ev)
		return err
	}
	for _, m := range v.PaymentMethods {
		if err := add("payment_method", m, v.PaymentEvidence); err != nil {
			return err
		}
	}
	for _, l := range v.Levels {
		if err := add("level", l, ""); err != nil {
			return err
		}
	}
	for kind, val := range map[string]string{
		"existing_platform": v.ExistingPlatform, "summary": v.Summary,
		"has_cafeteria": v.HasCafeteria, "sells_uniforms": v.SellsUniforms,
	} {
		if val == "desconocido" {
			continue
		}
		if err := add(kind, val, ""); err != nil {
			return err
		}
	}

	best, _ := BestEmail(v)
	if _, err := tx.ExecContext(ctx, `
UPDATE accounts SET email = COALESCE(email, @p2), website_checked_at = SYSUTCDATETIME(),
    website_error = NULL, updated_at = SYSUTCDATETIME() WHERE id = @p1`, id, nullStr(best)); err != nil {
		return err
	}

	raw, _ := json.Marshal(map[string]any{"site": site, "verified": v})
	if _, err := tx.ExecContext(ctx, `
INSERT INTO source_records (source, source_key, account_id, raw)
VALUES ('website', @p1, @p2, @p3)`, id+":"+time.Now().UTC().Format("2006-01"), id, string(raw)); err != nil {
		return err
	}

	if err := audit.Append(ctx, tx, "step.model_call", id, map[string]any{"step": StepName, "call": call}); err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, "account.website_enriched", id, map[string]any{
		"pages": len(site.Pages), "emails": len(v.Emails), "people": len(v.People),
		"dropped_emails": v.DroppedEmails, "dropped_people": v.DroppedPeople,
		"dropped_evidence": v.DroppedEvidence, "robots_denied": len(site.Denied)}); err != nil {
		return err
	}

	if state.State(current) == state.Discovered {
		if err := state.Check(state.Discovered, state.Enriched); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE accounts SET state = @p2 WHERE id = @p1", id, string(state.Enriched)); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, "account.transition", id, map[string]any{
			"from": current, "to": state.Enriched, "by": StepName}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
