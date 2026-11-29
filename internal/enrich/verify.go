package enrich

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Verified is the extraction after deterministic checks against the source text.
type Verified struct {
	facts
	DroppedEmails   []string `json:"dropped_emails"`
	DroppedPeople   []string `json:"dropped_people"`
	DroppedEvidence bool     `json:"dropped_evidence"`
}

// Verify keeps only what the crawled text supports: an email must appear in the
// set found by the crawler, a person's name and the payment quote must appear in
// the text (ignoring case, accents and spacing). Nothing the model adds survives
// without a literal match.
func Verify(f facts, text string, crawled []string) Verified {
	v := Verified{facts: f}
	haystack := fold(text)
	known := map[string]bool{}
	for _, e := range crawled {
		known[strings.ToLower(strings.TrimSpace(e))] = true
	}

	v.Emails = nil // fresh slices: never write into the model's backing arrays
	seen := map[string]bool{}
	for _, e := range f.Emails {
		addr := strings.ToLower(strings.TrimSpace(e.Address))
		if !known[addr] {
			v.DroppedEmails = append(v.DroppedEmails, addr)
			continue
		}
		if !seen[addr] {
			seen[addr] = true
			e.Address = addr
			v.Emails = append(v.Emails, e)
		}
	}
	// Crawled addresses the model did not label are kept as general contacts.
	for _, e := range crawled {
		addr := strings.ToLower(strings.TrimSpace(e))
		if !seen[addr] {
			seen[addr] = true
			v.Emails = append(v.Emails, struct {
				Address string `json:"address"`
				Role    string `json:"role"`
			}{addr, "general"})
		}
	}

	v.People = nil
	for _, p := range f.People {
		name := strings.TrimSpace(p.Name)
		if len(fold(name)) < 5 || !strings.Contains(haystack, fold(name)) {
			v.DroppedPeople = append(v.DroppedPeople, name)
			continue
		}
		p.Name = name
		v.People = append(v.People, p)
	}

	if q := strings.TrimSpace(f.PaymentEvidence); q != "" && !strings.Contains(haystack, fold(q)) {
		v.PaymentEvidence, v.DroppedEvidence = "", true
	}
	return v
}

// BestEmail picks the address to contact first, by role.
func BestEmail(v Verified) (string, string) {
	order := []string{"direccion", "administracion", "admisiones", "cobranza", "general", "otro"}
	for _, role := range order {
		for _, e := range v.Emails {
			if e.Role == role {
				return e.Address, role
			}
		}
	}
	return "", ""
}

var foldMarks = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// fold lowercases, strips accents and collapses whitespace for literal matching.
func fold(s string) string {
	s, _, _ = transform.String(foldMarks, strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}
