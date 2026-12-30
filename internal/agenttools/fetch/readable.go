package fetch

import (
	"bytes"
	"mime"
	"net/url"
	"slices"
	"strconv"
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

const (
	// enough is how much text what is left of a page must have before it stands for the page.
	enough  = 200
	maxDeep = 512
	// kept marks a line of code, which keeps its spaces.
	kept = "\x00"
	// block marks where a new line would begin in a table's row. A short row stays one line.
	block    = "\x01"
	shortRow = 400
)

type part int

const (
	partMain part = iota
	partPage
	partAll
)

// PageText is a page as text. Menus counts the links that were left out with menus, headers and footers.
type PageText struct {
	Title, Text string
	Menus       int
}

// Readable is a page as text with links. Without full only its content: what repeats on each page of a site is left out,
// unless too little would be left.
func Readable(src string, base *url.URL, full bool) PageText {
	all := read(src, base, partAll)
	if full {
		return all.PageText
	}
	page := read(src, base, partPage)
	if !page.closed || short(page.Text, all.Text) {
		return all.PageText
	}
	if main := read(src, base, partMain); main.closed && !short(main.Text, page.Text) {
		page = main
	}
	page.Menus = max(all.links-page.links, 0)
	return page.PageText
}

func short(some, all string) bool { return len(some) < enough && len(some)*2 < len(all) }

type pageRead struct {
	PageText
	links int
	// closed is false when an area that was left out never ended.
	closed bool
}

var (
	void = map[string]bool{
		"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true, "link": true,
		"meta": true, "source": true, "track": true, "wbr": true, "p": true, "option": true,
	}
	around      = map[string]bool{"nav": true, "footer": true, "aside": true, "dialog": true}
	aroundRoles = map[string]bool{
		"navigation": true, "banner": true, "contentinfo": true, "complementary": true, "search": true, "dialog": true, "menu": true, "menubar": true,
	}
)

// areas follows which elements are open, as far as it takes to know what stands in a menu and what in the content.
type areas struct {
	part   part
	open   []string
	left   int
	main   int
	inside bool
}

func (a *areas) start(n string, attrs map[string]string) {
	if void[n] || len(a.open) >= maxDeep {
		return
	}
	a.open = append(a.open, n)
	role := attrs["role"]
	_, hidden := attrs["hidden"]
	switch content := n == "main" || n == "article" || role == "main"; {
	case a.part == partAll || a.left > 0:
	case around[n] || aroundRoles[role] || hidden && attrs["hidden"] != "until-found" || n == "header" && !slices.Contains(a.open, "main") && !slices.Contains(a.open, "article"):
		a.left = len(a.open)
	case content && a.main == 0:
		a.main = len(a.open)
	}
}

func (a *areas) end(n string) {
	i := len(a.open) - 1
	for i >= 0 && a.open[i] != n {
		i--
	}
	if i < 0 {
		return
	}
	a.open = a.open[:i]
	if a.left > i {
		a.left = 0
	}
	if a.main > i {
		a.main = 0
	}
}

func (a *areas) shows() bool { return a.left == 0 && (a.part != partMain || a.main > 0) }

func attributes(z *html.Tokenizer, more bool) map[string]string {
	out := map[string]string{}
	for more {
		var k, v []byte
		if k, v, more = z.TagAttr(); len(out) < 64 {
			if _, dup := out[string(k)]; !dup {
				out[string(k)] = string(v)
			}
		}
	}
	return out
}

func read(src string, base *url.URL, p part) pageRead {
	z := html.NewTokenizer(strings.NewReader(src))
	a := areas{part: p}
	out := pageRead{}
	title := ""
	var b, link, code bytes.Buffer
	var lists []int
	href, inLink, inTitle, inHeading, inRow, skip, pre := "", false, false, false, false, 0, 0
	seen, rowAt := map[string]bool{}, 0
	endRow := func() {
		if !inRow {
			return
		}
		inRow = false
		row := string(b.Bytes()[rowAt:])
		b.Truncate(rowAt)
		as := " "
		if len(row) > shortRow || strings.Count(row, block+"- ") > 1 {
			as = "\n"
		}
		b.WriteString(strings.ReplaceAll(row, block, as))
	}
	flush := func() {
		t := strings.Join(strings.Fields(link.String()), " ")
		switch {
		case t == "":
		case href == "#" && (t == "¶" || t == "#" || t == "🔗"):
		case href != "" && href != "#":
			t = strings.NewReplacer("[", "(", "]", ")").Replace(t)
			out.links++
			if p != partAll && seen[t+"\n"+href] {
				b.WriteString(t)
				break
			}
			seen[t+"\n"+href] = true
			b.WriteString("[" + t + "](" + href + ")")
		default:
			b.WriteString(t)
		}
		link.Reset()
		href, inLink = "", false
	}
	endCode := func() {
		pre = 0
		endRow()
		text := strings.Trim(strings.ReplaceAll(code.String(), "\r\n", "\n"), "\n")
		code.Reset()
		if strings.Trim(text, "0123456789 \t\n") == "" {
			return
		}
		b.WriteString("\n" + kept + "```\n")
		for l := range strings.SplitSeq(text, "\n") {
			b.WriteString(kept + strings.TrimRight(l, " \t\r") + "\n")
		}
		b.WriteString(kept + "```\n")
	}
	done := func() pageRead {
		if inLink {
			flush()
		}
		if pre > 0 {
			endCode()
		}
		endRow()
		out.Title, out.Text = textcap.Line(title, 300), textcap.Clean(tidy(b.String()), MaxReadable)
		out.closed = a.left == 0 || len(a.open) == 0
		return out
	}
	for b.Len()+code.Len() < MaxReadable {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return done()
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
			attrs := attributes(z, hasAttr)
			shown := a.shows()
			switch {
			case end:
				a.end(n)
			case tt == html.StartTagToken:
				a.start(n, attrs)
			}
			if !shown && !a.shows() {
				continue
			}
			if shown != a.shows() {
				if inLink {
					flush()
				}
				if pre > 0 {
					endCode()
				}
				b.WriteString("\n")
				inHeading = false
				continue
			}
			if n == "pre" {
				switch {
				case !end && pre == 0:
					if inLink {
						flush()
					}
					pre = 1
				case !end:
					pre++
				case pre == 1:
					endCode()
				case pre > 1:
					pre--
				}
				continue
			}
			if pre > 0 {
				if n == "br" || end && (n == "div" || n == "tr" || n == "p" || n == "li") && !bytes.HasSuffix(code.Bytes(), []byte("\n")) {
					code.WriteByte('\n')
				}
				continue
			}
			if n == "a" {
				if inLink {
					flush()
				}
				if !end {
					inLink, href = true, linkTarget(attrs["href"], base)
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
				case n == "tr":
					endRow()
					b.WriteString("\n")
					inRow, rowAt = !end, b.Len()
				case n == "table":
					endRow()
					b.WriteString("\n")
				case inRow && n == "li" && !end:
					b.WriteString(block + "- ")
				case inRow && n != "td" && n != "th":
					b.WriteString(block)
				case n == "td" || n == "th":
					if !end {
						b.WriteString(" | ")
					}
				case n == "li" && !end:
					item := "- "
					if i := len(lists) - 1; i >= 0 && lists[i] > 0 {
						item = strconv.Itoa(lists[i]) + ". "
						lists[i]++
					}
					b.WriteString("\n" + item)
				case n == "ul" || n == "ol":
					if end {
						lists = lists[:max(len(lists)-1, 0)]
					} else if len(lists) < maxDeep {
						lists = append(lists, map[string]int{"ol": 1}[n])
					}
					b.WriteString("\n")
				default:
					b.WriteString("\n")
				}
			}
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
				continue
			}
			if skip > 0 || !a.shows() {
				continue
			}
			text := bytes.ReplaceAll(bytes.ReplaceAll(z.Text(), []byte(kept), nil), []byte(block), nil)
			switch {
			case pre > 0:
				code.Write(text)
			case inLink:
				link.Write(text)
				link.WriteByte(' ')
			case inRow:
				b.Write(bytes.ReplaceAll(text, []byte("\n"), []byte(" ")))
			default:
				b.Write(text)
			}
		}
	}
	return done()
}

// linkTarget is the absolute address of a link, "#" for one within the page, and nothing for one that is no web address.
func linkTarget(href string, base *url.URL) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
		if u.Fragment != "" && u.Host == base.Host && u.Path == base.Path && u.RawQuery == base.RawQuery {
			return "#"
		}
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(u.String()) > 2048 {
		return ""
	}
	u.User = nil
	return strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(u.String())
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if code, ok := strings.CutPrefix(l, kept); ok {
			out = append(out, code)
			continue
		}
		l = strings.Trim(strings.Join(strings.Fields(l), " "), " |")
		if l == "" || strings.Trim(l, "-*") == "" || strings.Trim(l, "0123456789") == "." || strings.Trim(l, "#") == "" {
			continue
		}
		if strings.HasPrefix(l, "#") && len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
