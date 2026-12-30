package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	defaultFetchText = 48 << 10
	maxFetchText     = 90 << 10
	maxHeadings      = 40
	maxHeadingBytes  = 2000
	maxFetched       = 24
	maxFetchedAll    = 16 << 20
)

// readWish is what of a page a call wants.
type readWish struct {
	MaxBytes int    `json:"maxBytes"`
	Offset   int    `json:"offset"`
	Heading  string `json:"heading"`
	Full     bool   `json:"full"`
	Headers  bool   `json:"responseHeaders"`

	age time.Duration
}

func (w readWish) goesOn() bool { return w.Offset > 0 || w.Heading != "" }

// inParts gives a tool that reads pages the arguments for a part of one, also where its schema was written anew.
func inParts(t Tool) Tool {
	if t.Name != "http_fetch" {
		return t
	}
	var m map[string]any
	if json.Unmarshal(t.Schema, &m) != nil {
		return t
	}
	props, ok := m["properties"].(map[string]any)
	if !ok {
		return t
	}
	for name, p := range map[string]prop{
		"offset":          integer("Go on here: next of the last answer", 0, maxHeld),
		"heading":         str("Only the section under this heading", 200),
		"full":            {"type": "boolean", "description": "With menus, headers and footers"},
		"responseHeaders": {"type": "boolean", "description": "Response headers too"},
	} {
		if _, there := props[name]; !there {
			props[name] = p
		}
	}
	if b, err := json.Marshal(m); err == nil {
		t.Schema = b
	}
	return t
}

type section struct {
	Heading string `json:"heading"`
	Offset  int    `json:"offset"`
	level   int
}

// sectionsOf finds the headings of a readable page, not what looks like one in its code.
func sectionsOf(text string) (out []section) {
	at, code := 0, false
	for l := range strings.SplitAfterSeq(text, "\n") {
		line := strings.TrimRight(l, "\n")
		if line == "```" {
			code = !code
		}
		if level := len(line) - len(strings.TrimLeft(line, "#")); !code && level > 0 && level < 7 && strings.HasPrefix(line[level:], " ") {
			out = append(out, section{textcap.Line(line[level:], 100), at, level})
		}
		at += len(l)
	}
	return out
}

func sameHeading(a, b string) bool {
	plain := func(s string) string {
		return strings.ToLower(strings.Trim(strings.Join(strings.Fields(s), " "), "# "))
	}
	return plain(a) == plain(b)
}

// under is where the section of a heading begins and ends.
func under(text, heading string, all []section) (from, to int, ok bool) {
	i := slices.IndexFunc(all, func(s section) bool { return sameHeading(s.Heading, heading) })
	if i < 0 {
		want := strings.ToLower(strings.TrimSpace(strings.TrimLeft(heading, "# ")))
		i = slices.IndexFunc(all, func(s section) bool { return want != "" && strings.Contains(strings.ToLower(s.Heading), want) })
	}
	if i < 0 {
		return 0, 0, false
	}
	to = len(text)
	for _, s := range all[i+1:] {
		if s.level <= all[i].level {
			to = s.Offset
			break
		}
	}
	return all[i].Offset, to, true
}

// headings keeps the list short: first those of the lowest rank go.
func headings(all []section) []section {
	for level := 6; len(all) > maxHeadings && level > 1; level-- {
		all = slices.DeleteFunc(slices.Clone(all), func(s section) bool { return s.level >= level })
	}
	size := 0
	for i, s := range all[:min(len(all), maxHeadings)] {
		if size += len(s.Heading) + 30; size > maxHeadingBytes {
			return all[:i]
		}
	}
	return all[:min(len(all), maxHeadings)]
}

var githubFile = regexp.MustCompile(`^https://github\.com/([^/?#]+/[^/?#]+)/blob/([^?#]+)`)

func fetchResult(c Caller, mask *signin.Mask, resp fetch.Response, session, format string, w readWish) (Result, error) {
	most := w.MaxBytes
	if most <= 0 {
		most = defaultFetchText
	}
	most = c.share(min(most, maxFetchText))
	kind := resp.Headers["Content-Type"]
	head := struct {
		Status    int               `json:"status"`
		Hint      string            `json:"hint,omitempty"`
		Kept      string            `json:"fromMemory,omitempty"`
		URL       string            `json:"url"`
		Session   string            `json:"session,omitempty"`
		Title     string            `json:"title,omitempty"`
		Format    string            `json:"format"`
		Type      string            `json:"contentType,omitempty"`
		Encoding  string            `json:"encoding,omitempty"`
		Menus     int               `json:"menuLinksLeftOut,omitempty"`
		Truncated bool              `json:"truncated"`
		Offset    int               `json:"offset,omitempty"`
		Next      int               `json:"next,omitempty"`
		Length    int               `json:"length,omitempty"`
		Sections  []section         `json:"sections,omitempty"`
		Headers   map[string]string `json:"headers,omitempty"`
	}{Status: resp.Status, Hint: resp.Hint, URL: resp.URL, Session: session, Format: "raw", Type: kind, Truncated: resp.Truncated}
	if resp.Encoding != "text" {
		head.Encoding = resp.Encoding
	}
	if w.age > 0 {
		head.Kept = fmt.Sprintf("fetched %d s ago in this chat", max(int(w.age.Seconds()), 1))
	}
	if w.Headers || resp.Status < 200 || resp.Status > 299 || resp.Body == "" {
		head.Headers, head.Type = resp.Headers, ""
	}
	body := resp.Body
	if format != "raw" && resp.Encoding == "text" && fetch.IsHTML(kind) {
		base, _ := url.Parse(resp.URL)
		page := fetch.Readable(body, base, w.Full)
		head.Title, body, head.Menus = page.Title, page.Text, page.Menus
		head.Format, head.Type = "readable", ""
		if m := githubFile.FindStringSubmatch(resp.URL); m != nil && head.Hint == "" {
			head.Hint = "The file itself is at https://raw.githubusercontent.com/" + m[1] + "/" + m[2]
		}
	}
	if resp.Encoding == "text" && w.Offset == 0 && len(body) > most && isJSON(strings.TrimSpace(body)) {
		var b bytes.Buffer
		if json.Compact(&b, []byte(body)) == nil {
			h, err := plainJSON(head)
			return Result{Text: h + "\n\n" + b.String(), First: most}, err
		}
	}
	if mask.Active() {
		body = mask.Text(body)
	}
	all, from, to := []section(nil), min(w.Offset, len(body)), len(body)
	if head.Format == "readable" {
		all = sectionsOf(body)
	}
	if w.Heading != "" {
		a, z, ok := under(body, w.Heading, all)
		if !ok {
			head.Hint, head.Sections, head.Length = "This page has no such heading. sections names those it has", headings(all), len(body)
			h, err := plainJSON(head)
			return Result{Text: h}, err
		}
		from, to = max(a, from), z
	}
	for from > 0 && from < len(body) && body[from]&0xc0 == 0x80 {
		from--
	}
	from = min(from, to)
	piece := body[from:to]
	if len(piece) > most-maxHeadingBytes && !w.goesOn() {
		head.Sections = headings(all)
	}
	about, err := plainJSON(head)
	if err != nil {
		return Result{}, err
	}
	most = max(min(most, c.room()-len(about)-noteRoom), minRoom/4)
	if len(piece) <= most {
		head.Sections = nil
	} else {
		if resp.Encoding == "base64" {
			piece = piece[:most-most%4]
		} else {
			piece = piece[:textEnd(piece, most)]
		}
		head.Truncated, head.Next = true, from+len(piece)
	}
	if head.Next > 0 || from > 0 {
		head.Offset, head.Length = from, len(body)
	}
	h, err := plainJSON(head)
	if err != nil {
		return Result{}, err
	}
	return Result{Text: h + "\n\n" + piece}, nil
}

// textEnd is where to cut a text so that at most n bytes stay: after a line, else after a word.
func textEnd(s string, n int) int {
	if len(s) <= n {
		return len(s)
	}
	if i := strings.LastIndexByte(s[:n], '\n'); i > n/2 {
		return i + 1
	}
	a, _ := cutLine(s, n)
	return len(a)
}

type fetchedPage struct {
	key  string
	resp fetch.Response
	at   time.Time
	// again is until when the same call gets this answer; what goes on in it gets it as long as it is kept.
	again time.Time
}

// fetched keeps what the server fetched for a chat, so that the next part or the same question needs no second request.
type fetched struct {
	mu   sync.Mutex
	list []fetchedPage
	now  func() time.Time
}

func (f *fetched) time() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

func (f *fetched) key(ctx context.Context, c Caller, r fetch.Request) string {
	if fetch.Changes(r.Method) || strings.EqualFold(r.Method, http.MethodHead) || r.Body != "" {
		return ""
	}
	for k := range r.Headers {
		if k = http.CanonicalHeaderKey(k); k != "Accept" && k != "Accept-Language" && k != "User-Agent" {
			return ""
		}
	}
	r.URL, _, _ = strings.Cut(r.URL, "#")
	b, err := json.Marshal([]any{holder(ctx, c), r.URL, r.Headers})
	if err != nil {
		return ""
	}
	return string(b)
}

func (f *fetched) find(key string, goesOn bool) (fetch.Response, time.Duration, bool) {
	if key == "" {
		return fetch.Response{}, 0, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.time()
	for _, p := range f.list {
		if p.key == key && now.Sub(p.at) <= holdFor && (goesOn || now.Before(p.again)) {
			return p.resp, max(now.Sub(p.at), time.Millisecond), true
		}
	}
	return fetch.Response{}, 0, false
}

func (f *fetched) keep(key string, resp fetch.Response) {
	most, store := freshFor(resp.Headers["Cache-Control"])
	if key == "" || !store || resp.Status != http.StatusOK || len(resp.Body) > maxFetchedAll/4 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.time()
	list, all := []fetchedPage{{key: key, resp: resp, at: now, again: now.Add(most)}}, len(resp.Body)
	for _, p := range f.list {
		if p.key == key || now.Sub(p.at) > holdFor || len(list) == maxFetched || all+len(p.resp.Body) > maxFetchedAll {
			continue
		}
		all += len(p.resp.Body)
		list = append(list, p)
	}
	f.list = list
}

// freshFor is how long an answer stands for the same question, and whether it may be kept at all.
func freshFor(control string) (most time.Duration, store bool) {
	most = holdFor
	for d := range strings.SplitSeq(strings.ToLower(control), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(d), "=")
		switch name {
		case "no-store":
			return 0, false
		case "no-cache":
			most = 0
		case "max-age":
			if n, err := strconv.Atoi(strings.Trim(value, `"`)); err == nil {
				most = min(most, time.Duration(min(max(n, 0), 3600))*time.Second)
			}
		}
	}
	return most, true
}
