// Package web is a small, polite website reader: it honors robots.txt, reads the
// home page plus a few pages whose links look relevant, and returns their text,
// email addresses and phone links. It never submits forms or follows other hosts.
package web

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// UserAgent identifies the crawler to site owners.
const UserAgent = "ColmenaBot/0.1 (+https://github.com/EfraHdz-git/colmena)"

// Limits per site.
const (
	MaxPages     = 6               // home page + 5 linked pages
	MaxPageBytes = 1_500_000       // bytes read per page
	MaxTextChars = 12_000          // text kept per page
	PageDelay    = 1 * time.Second // between requests to the same site
)

// linkWords make a link worth following (matched against its URL and text).
var linkWords = []string{
	"contacto", "contact", "nosotros", "quienes", "about", "admision", "admisiones",
	"inscripcion", "inscripciones", "colegiatura", "cuotas", "pagos", "pago", "directorio",
	"director", "mision", "historia", "equipo", "staff", "admissions",
}

// Page is one fetched page.
type Page struct {
	URL  string `json:"url"`
	Text string `json:"text"`
}

// Site is everything read from one website.
type Site struct {
	Root   string   `json:"root"`
	Pages  []Page   `json:"pages"`
	Emails []string `json:"emails"`
	Phones []string `json:"phones"`
	Denied []string `json:"denied,omitempty"` // paths skipped because of robots.txt
}

// Crawler reads websites.
type Crawler struct {
	HTTP *http.Client
}

// New returns a crawler with conservative timeouts.
func New() *Crawler {
	return &Crawler{HTTP: &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}}
}

// Crawl reads a site starting at raw (with or without scheme).
func (c *Crawler) Crawl(ctx context.Context, raw string) (*Site, error) {
	root, err := normalizeRoot(raw)
	if err != nil {
		return nil, err
	}
	home, body, err := c.get(ctx, root)
	if err != nil && strings.HasPrefix(root, "https://") {
		root = "http://" + strings.TrimPrefix(root, "https://")
		home, body, err = c.get(ctx, root)
	}
	if err != nil {
		return nil, err
	}
	rules := c.robots(ctx, home)
	site := &Site{Root: home.String()}
	emails, phones := map[string]bool{}, map[string]bool{}

	queue := []*url.URL{home}
	seen := map[string]bool{key(home): true}
	first := true
	for len(queue) > 0 && len(site.Pages) < MaxPages {
		u := queue[0]
		queue = queue[1:]
		if !rules.allowed(u.Path) {
			site.Denied = append(site.Denied, u.Path)
			continue
		}
		if !first {
			select {
			case <-ctx.Done():
				return site, ctx.Err()
			case <-time.After(PageDelay):
			}
			var gerr error
			if _, body, gerr = c.get(ctx, u.String()); gerr != nil {
				continue // a broken subpage does not fail the site
			}
		}
		first = false
		text, links, mails, tels := parse(body, u)
		site.Pages = append(site.Pages, Page{URL: u.String(), Text: text})
		for _, m := range append(mails, FindEmails(text)...) {
			emails[m] = true
		}
		for _, t := range tels {
			phones[t] = true
		}
		for _, l := range links {
			if l.Host == home.Host && !seen[key(l)] && relevant(l) {
				seen[key(l)] = true
				queue = append(queue, l)
			}
		}
	}
	site.Emails, site.Phones = keys(emails), keys(phones)
	return site, nil
}

func (c *Crawler) get(ctx context.Context, raw string) (*url.URL, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "es-MX,es;q=0.9")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		return nil, nil, fmt.Errorf("not HTML: %s", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPageBytes))
	return resp.Request.URL, body, err
}

// parse returns visible text, links, mailto addresses and tel numbers.
func parse(body []byte, base *url.URL) (string, []*url.URL, []string, []string) {
	z := html.NewTokenizer(strings.NewReader(string(body)))
	var b strings.Builder
	var links []*url.URL
	var mails, tels []string
	skip := 0
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			text := collapse(b.String())
			if len(text) > MaxTextChars {
				text = text[:MaxTextChars]
			}
			return text, links, mails, tels
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if tag == "script" || tag == "style" || tag == "noscript" || tag == "svg" {
				if tt == html.StartTagToken {
					skip++
				}
				continue
			}
			if tag == "a" && hasAttr {
				for {
					k, v, more := z.TagAttr()
					if string(k) == "href" {
						href := strings.TrimSpace(string(v))
						switch {
						case strings.HasPrefix(strings.ToLower(href), "mailto:"):
							addr := strings.SplitN(href[7:], "?", 2)[0]
							mails = append(mails, strings.ToLower(strings.TrimSpace(addr)))
						case strings.HasPrefix(strings.ToLower(href), "tel:"):
							tels = append(tels, strings.TrimSpace(href[4:]))
						default:
							if u, err := base.Parse(href); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
								u.Fragment = ""
								links = append(links, u)
							}
						}
					}
					if !more {
						break
					}
				}
			}
			if tag == "br" || tag == "p" || tag == "div" || tag == "li" || strings.HasPrefix(tag, "h") {
				b.WriteString("\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "noscript", "svg":
				if skip > 0 {
					skip--
				}
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
				b.WriteString(" ")
			}
		}
	}
}

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// FindEmails returns plausible email addresses in text (lowercased), skipping
// image file names and example addresses.
func FindEmails(text string) []string {
	var out []string
	for _, m := range emailRe.FindAllString(text, -1) {
		m = strings.ToLower(strings.TrimRight(m, "."))
		if strings.HasSuffix(m, ".png") || strings.HasSuffix(m, ".jpg") || strings.HasSuffix(m, ".webp") ||
			strings.Contains(m, "example.") || strings.Contains(m, "sentry") || strings.Contains(m, "wixpress") {
			continue
		}
		out = append(out, m)
	}
	return out
}

func relevant(u *url.URL) bool {
	s := strings.ToLower(u.Path + " " + u.RawQuery)
	if strings.HasSuffix(s, ".pdf") || strings.HasSuffix(s, ".jpg") || strings.HasSuffix(s, ".png") {
		return false
	}
	for _, w := range linkWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func normalizeRoot(raw string) (string, error) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return "", fmt.Errorf("empty website")
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("bad website %q", raw)
	}
	return u.String(), nil
}

func key(u *url.URL) string { return strings.TrimRight(u.Host+u.Path, "/") + "?" + u.RawQuery }

func collapse(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// robotsRules holds Disallow prefixes for user agent "*".
type robotsRules struct{ disallow []string }

func (r robotsRules) allowed(path string) bool {
	if path == "" {
		path = "/"
	}
	for _, d := range r.disallow {
		if d != "" && strings.HasPrefix(path, d) {
			return false
		}
	}
	return true
}

func (c *Crawler) robots(ctx context.Context, home *url.URL) robotsRules {
	u := *home
	u.Path, u.RawQuery = "/robots.txt", ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return robotsRules{}
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return robotsRules{}
	}
	defer resp.Body.Close()
	return parseRobots(io.LimitReader(resp.Body, 200_000))
}

func parseRobots(r io.Reader) robotsRules {
	var rules robotsRules
	applies := false
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			applies = v == "*" || strings.Contains(strings.ToLower(v), "colmena")
		case "disallow":
			if applies {
				rules.disallow = append(rules.disallow, v)
			}
		}
	}
	return rules
}
