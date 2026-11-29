// Package brief writes a one-page meeting brief for a qualified account. The
// model sees only stored facts and the product description; the recommended
// contact must be one of the account's verified contacts.
package brief

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/EfraHdz-git/colmena/internal/audit"
	"github.com/EfraHdz-git/colmena/internal/budget"
	"github.com/EfraHdz-git/colmena/internal/llm"
	"github.com/EfraHdz-git/colmena/internal/state"
)

// Kind is the job kind; Step versions the prompt and schema.
const (
	Kind     = "brief.write"
	Step     = "brief.school.v2" // v2: claims lint, pain phrased as a hypothesis
	Provider = "bedrock"
)

// Payload names the account.
type Payload struct {
	AccountID string `json:"account_id"`
}

// Deps are what the step needs. Product is the product description (markdown).
type Deps struct {
	DB      *sql.DB
	Model   *llm.Client
	Gov     budget.Governor
	Product string
	Lint    []string // folded phrases that must not be presented as available
}

const system = `You prepare a short internal brief, in Spanish, for a salesperson who will contact a private
school in Guadalajara, Mexico. The goal of the first contact is a diagnostic visit, not a sale.
Use only the facts in the account JSON and the product description below. Never invent facts
about the school. When you mention a product capability, it must appear in the product description;
capabilities under "lo adaptamos contigo" must be described as something built together with the
school, never as finished. Payment reminders are not automatic today. WhatsApp is used for parent
login and for notices only. "likely_pain" is a hypothesis to confirm in the visit: phrase it as
"posiblemente" and base it on the facts. Keep every field short and concrete.

PRODUCT DESCRIPTION:
`

var tool = llm.Tool{
	Name:        "write_brief",
	Description: "Write the meeting brief for one school.",
	Properties: map[string]any{
		"hook":                map[string]any{"type": "string", "description": "1-2 sentences tying a fact about this school to a reason to talk"},
		"likely_pain":         map[string]any{"type": "string"},
		"what_we_know":        list("facts about the school, each from the account JSON"),
		"talking_points":      list("at most 4, each grounded in the product description"),
		"questions_to_ask":    list("3 questions for the diagnostic visit"),
		"adaptation_notes":    map[string]any{"type": "string", "description": "what would need adapting for this school, or empty"},
		"demo_asset":          map[string]any{"type": "string", "description": "what personalized demo to prepare"},
		"recommended_contact": map[string]any{"type": "string", "description": "exact name or email from contacts, or empty"},
		"channel":             map[string]any{"type": "string", "enum": []string{"email", "telefono", "visita"}},
	},
	Required: []string{"hook", "likely_pain", "what_we_know", "talking_points", "questions_to_ask",
		"adaptation_notes", "demo_asset", "recommended_contact", "channel"},
}

func list(desc string) map[string]any {
	return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}}
}

// Brief is the decoded tool input.
type Brief struct {
	Hook               string   `json:"hook"`
	LikelyPain         string   `json:"likely_pain"`
	WhatWeKnow         []string `json:"what_we_know"`
	TalkingPoints      []string `json:"talking_points"`
	QuestionsToAsk     []string `json:"questions_to_ask"`
	AdaptationNotes    string   `json:"adaptation_notes"`
	DemoAsset          string   `json:"demo_asset"`
	RecommendedContact string   `json:"recommended_contact"`
	Channel            string   `json:"channel"`

	// Set by the deterministic checks, not by the model.
	RemovedClaims []string `json:"removed_claims,omitempty"`
	ReviewFlags   []string `json:"review_flags,omitempty"`
}

// Handle writes the brief for a Qualified account and moves it to BriefReady.
func Handle(ctx context.Context, d Deps, p Payload) (string, error) {
	if strings.TrimSpace(d.Product) == "" {
		return "", errors.New("brief: product description is empty (COLMENA_PRODUCT_CONTEXT)")
	}
	if len(d.Lint) == 0 {
		return "", errors.New("brief: claims lint is empty (COLMENA_CLAIMS_LINT)")
	}
	facts, contacts, current, email, err := loadFacts(ctx, d.DB, p.AccountID)
	cur := state.State(current)
	if errors.Is(err, sql.ErrNoRows) || (cur != state.Qualified && cur != state.BriefReady) {
		return "skipped", nil
	}
	if err != nil {
		return "", err
	}
	if err := d.Gov.Allow(ctx, Provider); err != nil {
		return "", err
	}
	input, _ := json.MarshalIndent(facts, "", "  ")
	raw, call, merr := d.Model.Extract(ctx, system+d.Product, "ACCOUNT JSON:\n"+string(input), tool, 2048)
	if rerr := d.Gov.RecordCost(ctx, Provider, Step, p.AccountID, merr == nil, call.CostUSD); rerr != nil {
		return "", rerr
	}
	if merr != nil {
		return "", merr
	}
	var b Brief
	if err := json.Unmarshal(raw, &b); err != nil {
		return "", fmt.Errorf("decode brief: %w", err)
	}
	// Deterministic check: the recommended contact must be a verified contact.
	dropped := ""
	if rc := strings.TrimSpace(b.RecommendedContact); rc != "" && !knownContact(rc, contacts) {
		dropped, b.RecommendedContact = rc, ""
	}
	b.RemovedClaims, b.ReviewFlags = Lint(&b, d.Lint)
	if len(b.TalkingPoints) > 4 {
		b.TalkingPoints = b.TalkingPoints[:4]
	}
	out := "written"
	if len(b.ReviewFlags) > 0 {
		out = "written_flagged"
	}
	return out, save(ctx, d.DB, p.AccountID, cur, email != "", b, call, dropped)
}

func knownContact(s string, contacts []map[string]string) bool {
	s = strings.ToLower(s)
	for _, c := range contacts {
		if (c["name"] != "" && strings.Contains(s, strings.ToLower(c["name"]))) ||
			(c["email"] != "" && strings.Contains(s, c["email"])) {
			return true
		}
	}
	return false
}

func save(ctx context.Context, db *sql.DB, id string, cur state.State, hasEmail bool, b Brief, call llm.Call, dropped string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	body, _ := json.Marshal(b)
	if _, err := tx.ExecContext(ctx, `
MERGE briefs AS t USING (SELECT @p1 AS account_id) AS s ON t.account_id = s.account_id
WHEN MATCHED THEN UPDATE SET step = @p2, content = @p3, created_at = SYSUTCDATETIME()
WHEN NOT MATCHED THEN INSERT (account_id, step, content) VALUES (@p1, @p2, @p3);`,
		id, Step, string(body)); err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, "step.model_call", id, map[string]any{
		"step": Step, "call": call, "dropped_contact": dropped,
		"removed_claims": b.RemovedClaims, "review_flags": b.ReviewFlags}); err != nil {
		return err
	}
	if cur == state.BriefReady {
		return tx.Commit() // regenerated brief; no transition
	}
	via := state.ChampionPath
	if hasEmail {
		via = state.ContactFound
	}
	from := state.Qualified
	for _, to := range []state.State{via, state.BriefReady} {
		if err := state.Check(from, to); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE accounts SET state = @p2 WHERE id = @p1", id, string(to)); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, "account.transition", id, map[string]any{
			"from": from, "to": to, "by": Step}); err != nil {
			return err
		}
		from = to
	}
	return tx.Commit()
}
