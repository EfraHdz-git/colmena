package brief

import (
	"bufio"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// LoadLint reads one phrase per line ('#' starts a comment). A missing file
// means no lint terms, which the caller should treat as a configuration error.
func LoadLint(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var terms []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		if line != "" {
			terms = append(terms, fold(line))
		}
	}
	return terms, sc.Err()
}

// Lint removes talking points that match a forbidden claim and returns flags
// for matches in the other free-text fields, which a founder must review.
// It is deliberately literal: the model cannot argue its way past it.
func Lint(b *Brief, terms []string) (removed []string, flags []string) {
	match := func(s string) string {
		f := fold(s)
		for _, t := range terms {
			if strings.Contains(f, t) {
				return t
			}
		}
		return ""
	}
	kept := b.TalkingPoints[:0:0]
	for _, tp := range b.TalkingPoints {
		if t := match(tp); t != "" {
			removed = append(removed, tp)
			continue
		}
		kept = append(kept, tp)
	}
	b.TalkingPoints = kept
	// Adaptation notes may name unfinished capabilities by design, and questions
	// promise nothing, so only these fields are checked.
	for _, f := range []struct{ name, text string }{
		{"hook", b.Hook}, {"likely_pain", b.LikelyPain}, {"demo_asset", b.DemoAsset},
	} {
		if t := match(f.text); t != "" {
			flags = append(flags, f.name+": \""+t+"\"")
		}
	}
	return removed, flags
}

var foldMarks = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

func fold(s string) string {
	s, _, _ = transform.String(foldMarks, strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}
