package desk

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	linkOther  = msgscan.LinkOther
	maxAddress = 320
	cut        = "…"
)

func addressOf(s string) string { return strings.ToLower(textcap.Line(s, maxAddress)) }

// words are what a post says, with its code and its link taken out.
type words struct {
	title, text, code, link, linkKind, risk, hash string

	important bool
}

func (d *Desk) read(p appposts.Post, own []string) words {
	title, text := textcap.Line(p.Title, appposts.MaxTitle), textcap.Clean(p.Text, appposts.MaxText)
	whole := title + "\n" + text
	w := words{code: msgscan.Code(whole), hash: d.hash(p, title, text), important: p.Important}
	mask := ""
	if l, ok := linkOf(p.Links, own); ok {
		w.link, w.linkKind, w.risk, mask = l.URL, l.Kind, msgscan.Risk(whole, l), msgscan.MaskURL(l.URL)
	}
	w.title, w.text = textcap.Line(hide(title, w.code), appposts.MaxTitle), tidy(hide(text, w.code), mask)
	return w
}

// hide takes the links out before the code: a code inside an address would cut it in two and leave its end.
func hide(s, code string) string {
	s = msgscan.HideLinks(s)
	if code != "" {
		s = msgscan.Cut(s, code, cut)
	}
	return s
}

// tidy drops the lines that had nothing but the code or the link.
func tidy(s, mask string) string {
	out := []string{}
	for l := range strings.SplitSeq(s, "\n") {
		bare := strings.Trim(l, " \t<>[]()*_.:")
		if bare == cut || mask != "" && bare == mask || bare == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		if bare == "" {
			l = ""
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// linkOf is the link worth a button: of the app itself before any other, and one that signs in, confirms or resets before the first.
func linkOf(links []msgscan.Anchor, own []string) (msgscan.Link, bool) {
	scored := msgscan.Links("", links)
	for _, mine := range []bool{true, false} {
		if i := slices.IndexFunc(scored, func(l msgscan.Link) bool { return l.Kind != linkOther && leadsTo(l.URL, own) == mine }); i >= 0 {
			return scored[i], true
		}
		if !mine {
			break
		}
		for _, a := range links {
			for _, l := range msgscan.Links("", []msgscan.Anchor{a}) {
				if leadsTo(l.URL, own) {
					return l, true
				}
			}
		}
	}
	if len(scored) > 0 && scored[0].Score > 0 {
		return scored[0], true
	}
	return msgscan.Link{}, false
}

// leadsTo compares scheme, host and port, and nothing that only looks alike.
func leadsTo(link string, own []string) bool {
	at := origin(link)
	return at != "" && slices.ContainsFunc(own, func(o string) bool { return origin(o) == at })
}

func origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return ""
	}
	port := map[string]string{"http": "80", "https": "443"}[u.Scheme]
	if port == "" {
		return ""
	}
	if u.Port() != "" {
		port = u.Port()
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

func hostOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (d *Desk) hash(p appposts.Post, title, text string) string {
	all := []string{string(p.Kind), title, text}
	for _, l := range p.Links {
		all = append(all, l.URL)
	}
	b, _ := json.Marshal(all)
	h := hmac.New(sha256.New, d.key)
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil)[:16])
}
