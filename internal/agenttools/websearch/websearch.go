package websearch

import (
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxQuery = 500
	MaxLinks = 50
)

var engines = map[string]struct {
	search string
	own    []string
}{
	"duckduckgo": {"https://html.duckduckgo.com/html/?q=", []string{"duckduckgo.com"}},
	"bing":       {"https://www.bing.com/search?q=", []string{"bing.com", "bing.net", "microsoft.com", "msn.com"}},
	"google":     {"https://www.google.com/search?hl=en&q=", []string{"google.com", "googleusercontent.com", "gstatic.com"}},
}

var EngineNames = []string{"duckduckgo", "bing", "google"}

func URL(engine, query string) (string, bool) {
	e, ok := engines[engine]
	query = strings.Join(strings.Fields(query), " ")
	if !ok || query == "" || len(query) > MaxQuery || !utf8.ValidString(query) {
		return "", false
	}
	u := e.search + url.QueryEscape(query)
	return u, agenttools.ValidNavigateURL(u)
}

func Results(engine string, links []agenttools.Link, limit int) []agenttools.Link {
	e := engines[engine]
	out := []agenttools.Link{}
	seen := map[string]bool{}
	limit = min(max(limit, 1), MaxLinks)
	for _, l := range links {
		if len(out) >= limit {
			break
		}
		u, err := url.Parse(unwrap(l.Href))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(u.String()) > 2048 || textcap.Line(u.String(), 2048) != u.String() {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if slices.ContainsFunc(e.own, func(d string) bool { return host == d || strings.HasSuffix(host, "."+d) }) ||
			engine == "google" && (strings.HasPrefix(host, "google.") || strings.Contains(host, ".google.")) {
			continue
		}
		u.Fragment = ""
		href, text := u.String(), textcap.Line(l.Text, 300)
		if text == "" || seen[href] {
			continue
		}
		seen[href] = true
		out = append(out, agenttools.Link{Href: href, Text: text})
	}
	return out
}

func unwrap(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	q := u.Query()
	host := strings.ToLower(u.Hostname())
	switch {
	case strings.HasSuffix(host, "duckduckgo.com") && u.Path == "/l/":
		return q.Get("uddg")
	case (host == "www.google.com" || strings.HasPrefix(host, "www.google.")) && u.Path == "/url":
		if t := q.Get("q"); t != "" {
			return t
		}
		return q.Get("url")
	case strings.HasSuffix(host, "bing.com") && u.Path == "/ck/a":
		enc, ok := strings.CutPrefix(q.Get("u"), "a1")
		if !ok {
			return ""
		}
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "="))
		if err != nil || !utf8.Valid(b) {
			return ""
		}
		return string(b)
	}
	return href
}
