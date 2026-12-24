package mailparse

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/popcan-app/popcan/internal/textcap"
)

var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "table": true, "blockquote": true, "pre": true, "hr": true, "section": true, "article": true,
}

func HTMLText(src string) string {
	if len(src) > maxPartRead {
		src = src[:maxPartRead]
	}
	z := html.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	skip := 0
	for b.Len() < MaxText*4 {
		switch z.Next() {
		case html.ErrorToken:
			return tidy(b.String())
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			n := string(name)
			if n == "script" || n == "style" || n == "head" || n == "title" {
				skip++
			}
			if blockTags[n] {
				b.WriteByte('\n')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			n := string(name)
			if (n == "script" || n == "style" || n == "head" || n == "title") && skip > 0 {
				skip--
			}
			if blockTags[n] {
				b.WriteByte('\n')
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		}
	}
	return tidy(b.String())
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

const (
	MaxImages   = 20
	maxImageURL = 2048
)

func HTMLImages(src string) []string {
	if len(src) > maxPartRead {
		src = src[:maxPartRead]
	}
	z := html.NewTokenizer(strings.NewReader(src))
	var out []string
	for len(out) < MaxImages {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			if string(name) != "img" || !more {
				continue
			}
			var link string
			pixel := 0
			for {
				k, v, next := z.TagAttr()
				switch string(k) {
				case "src":
					link = string(v)
				case "width", "height":
					if n := strings.TrimSpace(strings.TrimSuffix(string(v), "px")); n == "0" || n == "1" {
						pixel++
					}
				}
				if !next {
					break
				}
			}
			if pixel > 0 {
				continue
			}
			if u := ImageURL(link); u != "" && !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	return out
}

const (
	MaxLinks      = 40
	maxAnchorText = 200
)

type Link struct {
	URL  string
	Text string
}

func HTMLLinks(src string) []Link {
	if len(src) > maxPartRead {
		src = src[:maxPartRead]
	}
	z := html.NewTokenizer(strings.NewReader(src))
	var out []Link
	var cur *Link
	var text strings.Builder
	end := func() {
		if cur != nil {
			cur.Text = textcap.Line(text.String(), maxAnchorText)
			if !slices.ContainsFunc(out, func(l Link) bool { return l.URL == cur.URL }) {
				out = append(out, *cur)
			}
		}
		cur = nil
		text.Reset()
	}
	for len(out) < MaxLinks {
		switch z.Next() {
		case html.ErrorToken:
			end()
			return out
		case html.StartTagToken:
			name, more := z.TagName()
			if string(name) != "a" {
				continue
			}
			end()
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				if string(k) == "href" {
					if u := webURL(string(v)); u != nil {
						cur = &Link{URL: u.String()}
					}
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "a" {
				end()
			}
		case html.TextToken:
			if cur != nil && text.Len() < maxAnchorText*4 {
				text.Write(z.Text())
				text.WriteByte(' ')
			}
		}
	}
	return out
}

func ImageURL(raw string) string {
	u := webURL(raw)
	if u == nil {
		return ""
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

func webURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxImageURL || !textcap.Valid(raw, maxImageURL) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil
	}
	return u
}

func SniffImage(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	switch ct := http.DetectContentType(b); ct {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return ct
	}
	return ""
}
