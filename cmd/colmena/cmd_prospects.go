package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EfraHdz-git/colmena/internal/brief"
)

// prospectsReport writes a Markdown review file of accounts with briefs, for
// the founders to read before any outreach. It goes to private/ (never committed).
func prospectsReport(ctx context.Context, db *sql.DB, path string) (int, error) {
	rows, err := db.QueryContext(ctx, `
SELECT LOWER(CONVERT(NVARCHAR(36), a.id)), a.name, ISNULL(a.students, 0), ISNULL(a.score, 0),
       ISNULL(a.score_reason, ''), a.state, ISNULL(a.email, ''), ISNULL(a.phone, ''),
       ISNULL(a.website, ''), ISNULL(a.maps_uri, ''), ISNULL(a.colonia, ''), b.content
FROM accounts a JOIN briefs b ON b.account_id = a.id
ORDER BY a.score DESC, a.students DESC`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var out strings.Builder
	fmt.Fprintf(&out, "# Colmena prospects: private schools, Guadalajara metro\n\nGenerated %s. Internal; do not share.\n\n",
		time.Now().Format("2006-01-02 15:04"))
	n := 0
	for rows.Next() {
		var id, name, reason, st, email, phone, web, maps, colonia, content string
		var students, sc int
		if err := rows.Scan(&id, &name, &students, &sc, &reason, &st, &email, &phone, &web, &maps, &colonia, &content); err != nil {
			return n, err
		}
		var b brief.Brief
		if err := json.Unmarshal([]byte(content), &b); err != nil {
			return n, err
		}
		n++
		fmt.Fprintf(&out, "## %d. %s (score %d)\n\n", n, name, sc)
		fmt.Fprintf(&out, "- **Students (SEP 2025-26):** %d · **Colonia:** %s · **State:** %s\n", students, colonia, st)
		fmt.Fprintf(&out, "- **Email:** %s · **Phone:** %s\n", orDash(email), orDash(phone))
		fmt.Fprintf(&out, "- **Website:** %s · **Maps:** %s\n", orDash(web), orDash(maps))
		fmt.Fprintf(&out, "- **Why qualified:** %s\n", reason)
		if b.RecommendedContact != "" {
			fmt.Fprintf(&out, "- **Contact first:** %s (via %s)\n", b.RecommendedContact, b.Channel)
		} else {
			fmt.Fprintf(&out, "- **Contact first:** no verified person; via %s\n", b.Channel)
		}
		if len(b.ReviewFlags) > 0 {
			fmt.Fprintf(&out, "- **REVIEW before use:** possible overclaim in %s\n", strings.Join(b.ReviewFlags, "; "))
		}
		if len(b.RemovedClaims) > 0 {
			fmt.Fprintf(&out, "- **Removed by claims lint:** %d talking point(s)\n", len(b.RemovedClaims))
		}
		fmt.Fprintf(&out, "\n**Hook.** %s\n\n**Likely pain.** %s\n\n", b.Hook, b.LikelyPain)
		section(&out, "What we know", b.WhatWeKnow)
		section(&out, "Talking points", b.TalkingPoints)
		section(&out, "Questions for the visit", b.QuestionsToAsk)
		if b.AdaptationNotes != "" {
			fmt.Fprintf(&out, "**Adaptation.** %s\n\n", b.AdaptationNotes)
		}
		fmt.Fprintf(&out, "**Demo to prepare.** %s\n\n`account %s`\n\n---\n\n", b.DemoAsset, id)
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return n, err
	}
	return n, os.WriteFile(path, []byte(out.String()), 0o600)
}

func section(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "**%s.**\n\n", title)
	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}
	b.WriteString("\n")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
