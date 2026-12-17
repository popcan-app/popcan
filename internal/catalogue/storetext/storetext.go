// Package storetext turns the texts of app stores into plain blocks.
package storetext

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxSource = 256 << 10
	maxTokens = 50_000
)

var breaks = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.Ul: true, atom.Ol: true, atom.Table: true, atom.Tr: true, atom.Blockquote: true, atom.Hr: true, atom.Pre: true, atom.Section: true,
}

var hidden = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Iframe: true, atom.Title: true, atom.Textarea: true, atom.Noframes: true, atom.Noembed: true, atom.Xmp: true, atom.Plaintext: true}

// Blocks keeps the text and drops every tag, address and control character. most caps all the text in runes.
func Blocks(src string, most int) []catalogue.Block {
	out := []catalogue.Block{}
	if len(src) > maxSource {
		src = strings.ToValidUTF8(src[:maxSource], "")
	}
	var b strings.Builder
	kind := "paragraph"
	flush := func(next string) {
		text := textcap.Clean(strings.Join(strings.Fields(b.String()), " "), most)
		if k, ok := strings.CutPrefix(text, "* "); ok && kind == "paragraph" {
			kind, text = "item", k
		} else if k, ok := strings.CutPrefix(text, "• "); ok && kind == "paragraph" {
			kind, text = "item", k
		}
		if text != "" && len(out) < catalogue.MaxBlocks {
			out = append(out, catalogue.Block{Kind: kind, Text: text})
			most -= len([]rune(text))
		}
		b.Reset()
		kind = next
	}
	z := html.NewTokenizer(strings.NewReader(src))
	skip := 0
	for n := 0; n < maxTokens && most > 0 && len(out) < catalogue.MaxBlocks; n++ {
		switch z.Next() {
		case html.ErrorToken:
			flush("paragraph")
			return out
		case html.TextToken:
			if skip > 0 {
				continue
			}
			for i, line := range strings.Split(string(z.Text()), "\n") {
				if i > 0 {
					flush(kindAfterLine(kind))
				}
				b.WriteString(line)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch a := atom.Lookup(name); {
			case hidden[a]:
				skip++
			case skip > 0:
			case a == atom.Li:
				flush("item")
			case heading(a):
				flush("heading")
			case breaks[a]:
				flush("paragraph")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch a := atom.Lookup(name); {
			case hidden[a]:
				skip = max(0, skip-1)
			case skip > 0:
			case a == atom.Li || heading(a) || breaks[a]:
				flush("paragraph")
			}
		}
	}
	flush("paragraph")
	return out
}

func kindAfterLine(kind string) string {
	if kind == "item" || kind == "heading" {
		return kind
	}
	return "paragraph"
}

func heading(a atom.Atom) bool {
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return true
	}
	return false
}

// Link keeps an address only when a person can safely press it: https or http, a host, no credentials, no odd characters.
func Link(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 || !textcap.Valid(raw, 2048) || strings.ContainsAny(raw, " \"'<>`\\") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return ""
	}
	return u.String()
}
