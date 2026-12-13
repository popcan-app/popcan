package fetch

import (
	"bytes"
	"mime"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/popcan-app/popcan/internal/textcap"
)

const MaxReadable = 1 << 20

func Text(body []byte, contentType string) (string, bool) {
	if utf8.Valid(body) {
		return string(body), true
	}
	for cut := 1; cut <= 3 && cut < len(body); cut++ {
		tail := body[len(body)-cut:]
		if utf8.RuneStart(tail[0]) && !utf8.FullRune(tail) && utf8.Valid(body[:len(body)-cut]) {
			return string(body[:len(body)-cut]), true
		}
	}
	if !textual(contentType) {
		return "", false
	}
	enc, _, _ := charset.DetermineEncoding(body, contentType)
	out, err := enc.NewDecoder().Bytes(body)
	if err != nil || !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

func textual(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return strings.HasPrefix(mt, "text/") || strings.HasSuffix(mt, "+xml") || strings.HasSuffix(mt, "+json") ||
		mt == "application/json" || mt == "application/xml" || mt == "application/javascript"
}

func IsHTML(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "text/html" || mt == "application/xhtml+xml")
}

var (
	skipped = map[string]bool{"script": true, "style": true, "noscript": true, "svg": true, "template": true, "iframe": true, "head": true, "select": true, "button": true}
	blocks  = map[string]bool{
		"p": true, "div": true, "br": true, "tr": true, "table": true, "blockquote": true, "pre": true, "hr": true, "section": true,
		"article": true, "header": true, "footer": true, "nav": true, "aside": true, "main": true, "ul": true, "ol": true, "dl": true,
		"dt": true, "dd": true, "form": true, "figure": true, "figcaption": true, "address": true, "li": true,
	}
	headings = map[string]string{"h1": "# ", "h2": "## ", "h3": "### ", "h4": "#### ", "h5": "##### ", "h6": "###### "}
)

func Readable(src string, base *url.URL) (title, text string) {
	z := html.NewTokenizer(strings.NewReader(src))
	var b, link bytes.Buffer
	href, inLink, inTitle, inHeading, skip := "", false, false, false, 0
	flush := func() {
		t := strings.Join(strings.Fields(link.String()), " ")
		switch {
		case t == "":
		case href != "":
			b.WriteString("[" + strings.NewReplacer("[", "(", "]", ")").Replace(t) + "](" + href + ")")
		default:
			b.WriteString(t)
		}
		link.Reset()
		href, inLink = "", false
	}
	for b.Len() < MaxReadable {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if inLink {
				flush()
			}
			return textcap.Line(title, 300), textcap.Clean(tidy(b.String()), MaxReadable)
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, hasAttr := z.TagName()
			n := string(name)
			end := tt == html.EndTagToken
			if n == "body" {
				skip = 0
			}
			if n == "title" && (title == "" || end) {
				inTitle = !end && tt != html.SelfClosingTagToken
				continue
			}
			if skipped[n] && tt != html.SelfClosingTagToken && n != "br" {
				if end {
					skip = max(skip-1, 0)
				} else {
					skip++
				}
				continue
			}
			if skip > 0 {
				continue
			}
			if n == "a" {
				if inLink {
					flush()
				}
				if !end {
					inLink, href = true, linkTarget(z, hasAttr, base)
				}
				continue
			}
			if p, ok := headings[n]; ok {
				if inLink {
					flush()
				}
				b.WriteString("\n\n")
				if !end {
					b.WriteString(p)
				}
				inHeading = !end
				continue
			}
			if inHeading && (blocks[n] || n == "td" || n == "th" || n == "span") {
				b.WriteByte(' ')
				continue
			}
			if blocks[n] || n == "td" || n == "th" {
				if inLink {
					flush()
				}
				switch {
				case n == "td" || n == "th":
					if !end {
						b.WriteString(" | ")
					}
				case n == "li" && !end:
					b.WriteString("\n- ")
				default:
					b.WriteString("\n")
				}
			}
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
				continue
			}
			if skip > 0 {
				continue
			}
			if inLink {
				link.Write(z.Text())
				link.WriteByte(' ')
				continue
			}
			b.Write(z.Text())
		}
	}
	if inLink {
		flush()
	}
	return textcap.Line(title, 300), textcap.Clean(tidy(b.String()), MaxReadable)
}

func linkTarget(z *html.Tokenizer, hasAttr bool, base *url.URL) string {
	for hasAttr {
		var k, v []byte
		k, v, hasAttr = z.TagAttr()
		if string(k) != "href" {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(string(v)))
		if err != nil {
			return ""
		}
		if base != nil {
			u = base.ResolveReference(u)
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(u.String()) > 2048 {
			return ""
		}
		u.User = nil
		return strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(u.String())
	}
	return ""
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.Trim(strings.Join(strings.Fields(l), " "), " |")
		if l == "" || l == "-" {
			continue
		}
		if strings.HasPrefix(l, "#") && len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
