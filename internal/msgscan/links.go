package msgscan

import (
	"cmp"
	"math"
	"net"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

const (
	LinkThreshold = 0.6
	MaxLinks      = 40
	maxURL        = 2048
	maxAnchorText = 200
)

const (
	LinkConfirm = "confirm"
	LinkMagic   = "magic"
	LinkReset   = "reset"
	LinkOther   = "other"
)

type Anchor struct {
	URL  string
	Text string
}

type Link struct {
	URL   string  `json:"url"`
	Host  string  `json:"host"`
	Kind  string  `json:"kind" enum:"confirm,magic,reset,other"`
	Score float64 `json:"score"`
}

type cue struct {
	word string
	kind string
}

var pathCues = []cue{
	{"reset", LinkReset},
	{"magic", LinkMagic},
	{"signin", LinkMagic},
	{"sign-in", LinkMagic},
	{"login", LinkMagic},
	{"token", LinkMagic},
	{"verify", LinkConfirm},
	{"confirm", LinkConfirm},
	{"activate", LinkConfirm},
	{"?code=", LinkConfirm},
	{"&code=", LinkConfirm},
}

var textCues = []cue{
	{"reset", LinkReset},
	{"sign in", LinkMagic},
	{"log in", LinkMagic},
	{"login", LinkMagic},
	{"verify", LinkConfirm},
	{"confirm", LinkConfirm},
	{"activate", LinkConfirm},
}

var badWords = []string{"unsubscribe", "optout", "opt-out", "preferences", "privacy", "terms", "policy", "manage-email", "email-settings"}

var imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico"}

// Links scores every http(s) link of a message: the anchors of its HTML part and the URLs in
// its text. Best first; at most MaxLinks.
// Secretive text carries a code, or a link that may sign someone in.
func Secretive(text string) bool { return Suspect(text) != "" || len(Links(text, nil)) > 0 }

func Links(text string, anchors []Anchor) []Link {
	seen := map[string]bool{}
	var out []Link
	add := func(raw, label string) {
		if len(out) >= MaxLinks {
			return
		}
		u, ok := cleanURL(raw)
		if !ok || seen[u.String()] {
			return
		}
		seen[u.String()] = true
		out = append(out, score(u, label))
	}
	for _, a := range anchors {
		label := a.Text
		if len(label) > maxAnchorText {
			label = label[:maxAnchorText]
		}
		add(a.URL, label)
	}
	if len(text) > maxScan {
		text = text[:maxScan]
	}
	for f := range strings.FieldsSeq(text) {
		if i := strings.Index(f, "http"); i >= 0 {
			f = f[i:]
		}
		if strings.HasPrefix(f, "https://") || strings.HasPrefix(f, "http://") {
			add(strings.TrimRight(f, ".,;:!?)]>\"'"), "")
		}
	}
	slices.SortStableFunc(out, func(a, b Link) int { return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.URL, b.URL)) })
	return out
}

// BestLink is the best scored link when it scores at least LinkThreshold.
func BestLink(text string, anchors []Anchor) (Link, bool) {
	ls := Links(text, anchors)
	if len(ls) == 0 || ls[0].Score < LinkThreshold {
		return Link{}, false
	}
	return ls[0], true
}

func cleanURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURL {
		return nil, false
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f {
			return nil, false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	u.Host = strings.ToLower(u.Host)
	return u, len(u.String()) <= maxURL
}

func score(u *url.URL, label string) Link {
	l := Link{URL: u.String(), Host: u.Hostname(), Kind: LinkOther}
	where := strings.ToLower(u.EscapedPath() + "?" + u.RawQuery + "#" + u.EscapedFragment())
	text := strings.ToLower(label)
	s := 0.0
	if u.Scheme == "https" {
		s += 0.1
	}
	if c, ok := firstCue(where, pathCues); ok {
		s += 0.5
		l.Kind = c.kind
	}
	if c, ok := firstCue(text, textCues); ok {
		s += 0.5
		if l.Kind == LinkOther {
			l.Kind = c.kind
		}
	}
	if containsAny(where, badWords) || containsAny(text, badWords) {
		s -= 0.8
	}
	path := strings.ToLower(u.Path)
	if slices.ContainsFunc(imageExts, func(e string) bool { return strings.HasSuffix(path, e) }) {
		s -= 0.8
	}
	l.Score = math.Round(min(max(s, 0), 1)*100) / 100
	if l.Score < LinkThreshold {
		l.Kind = LinkOther
	}
	return l
}

func firstCue(s string, cues []cue) (cue, bool) {
	for _, c := range cues {
		if strings.Contains(s, c.word) {
			return c, true
		}
	}
	return cue{}, false
}

// MaskURL leaves the scheme and the host of a link, for showing where it leads without handing it out.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	out := u.Scheme + "://" + u.Host
	if strings.Trim(u.EscapedPath(), "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		out += "/…"
	}
	return out
}

// Site is the registrable domain of a host, or the host itself where there is none, such as an address.
func Site(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && net.ParseIP(host) == nil {
		return d
	}
	return host
}
