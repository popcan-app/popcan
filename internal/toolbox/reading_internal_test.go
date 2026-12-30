package toolbox

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/signin"
)

type readHead struct {
	Status    int               `json:"status"`
	Kept      string            `json:"fromMemory"`
	Hint      string            `json:"hint"`
	Truncated bool              `json:"truncated"`
	Offset    int               `json:"offset"`
	Next      int               `json:"next"`
	Length    int               `json:"length"`
	Sections  []section         `json:"sections"`
	Headers   map[string]string `json:"headers"`
}

func readPage(t *testing.T, c Caller, resp fetch.Response, format string, w readWish) (readHead, string, Result) {
	t.Helper()
	res, err := fetchResult(c, nil, resp, "", format, w)
	if err != nil {
		t.Fatal(err)
	}
	head, body, _ := strings.Cut(res.Text, "\n\n")
	var h readHead
	if err := json.Unmarshal([]byte(head), &h); err != nil {
		t.Fatal(err, head)
	}
	return h, body, res
}

func longPage() fetch.Response {
	var b strings.Builder
	b.WriteString("<main><h1>Guide</h1><p>Start</p>")
	for i := range 30 {
		fmt.Fprintf(&b, "<h2>Part %d</h2><p>%s</p><pre># not a heading\n  indented: %d</pre>", i, strings.Repeat("ключ value ", 60), i)
	}
	return fetch.Response{Status: 200, URL: "https://docs.example/", Headers: map[string]string{"Content-Type": "text/html", "Etag": "x"}, Body: b.String(), Encoding: "text"}
}

func TestALongPageGoesOnAndHasSections(t *testing.T) {
	t.Parallel()
	c, page := Caller{Kind: "agent", Room: 8800}, longPage()
	whole := fetch.Readable(page.Body, nil, false).Text
	var got strings.Builder
	for at := 0; ; {
		h, body, res := readPage(t, c, page, "", readWish{Offset: at})
		if len(res.Text) > c.room() || h.Headers != nil || h.Length != len(whole) || h.Offset != at {
			t.Fatalf("%d bytes, %+v", len(res.Text), h)
		}
		if at == 0 && (len(h.Sections) != 31 || h.Sections[3].Heading != "Part 2") {
			t.Fatalf("%+v", h.Sections)
		}
		got.WriteString(body)
		if h.Next == 0 {
			break
		}
		at = h.Next
	}
	if got.String() != whole {
		t.Fatal("the parts are not the page")
	}
	h, body, _ := readPage(t, c, page, "", readWish{Heading: "## part 7"})
	if !strings.HasPrefix(body, "## Part 7\n") || strings.Contains(body, "Part 8") || !strings.Contains(body, "  indented: 7") || h.Next != 0 {
		t.Fatalf("%+v %s", h, body)
	}
	if h, _, _ = readPage(t, c, page, "", readWish{Heading: "nowhere"}); h.Hint == "" || len(h.Sections) == 0 {
		t.Fatalf("%+v", h)
	}
	if h, _, _ = readPage(t, c, page, "", readWish{Headers: true}); h.Headers["Etag"] != "x" {
		t.Fatal("no headers", h)
	}
	page.Status = 404
	if h, _, _ = readPage(t, c, page, "", readWish{}); h.Headers["Etag"] != "x" {
		t.Fatal("a failure says nothing of its headers", h)
	}
}

func TestLongJSONOfASiteStaysJSON(t *testing.T) {
	t.Parallel()
	body := "[\n" + strings.Repeat("  {\"a\": \"b c\"},\n", 3000) + "  1\n]"
	_, text, res := readPage(t, Caller{Kind: "agent", Room: 8800}, fetch.Response{Status: 200, URL: "https://api.example/", Headers: map[string]string{"Content-Type": "application/json"}, Body: body, Encoding: "text"}, "", readWish{})
	if !json.Valid([]byte(text)) || res.First == 0 {
		t.Fatalf("%.200s", text)
	}
	part, more := partOf(res.Text, 8000, 1)
	if _, first, _ := strings.Cut(part, "\n\n"); !more || !json.Valid([]byte(first)) {
		t.Fatalf("%.200s", part)
	}
}

func TestAFileAtGitHubNamesItsText(t *testing.T) {
	t.Parallel()
	h, _, _ := readPage(t, Caller{}, fetch.Response{Status: 200, URL: "https://github.com/a/b/blob/main/docker/compose.yml", Headers: map[string]string{"Content-Type": "text/html"}, Body: "<p>x</p>", Encoding: "text"}, "", readWish{})
	if !strings.HasSuffix(h.Hint, "https://raw.githubusercontent.com/a/b/main/docker/compose.yml") {
		t.Fatal(h.Hint)
	}
}

func TestAPartNeverShowsHalfASecret(t *testing.T) {
	t.Parallel()
	mask := signin.NewMask(time.Now)
	const secret = "correct-horse-battery"
	mask.Add(secret, time.Now().Add(time.Hour))
	page := fetch.Response{Status: 200, URL: "https://x.example/", Headers: map[string]string{"Content-Type": "text/plain"}, Body: strings.Repeat("a ", 100) + secret + strings.Repeat(" b", 100), Encoding: "text"}
	for at := 195; at < 225; at++ {
		res, err := fetchResult(Caller{}, mask, page, "", "raw", readWish{Offset: at})
		if err != nil || strings.Contains(res.Text, "battery") {
			t.Fatal(at, err, res.Text)
		}
	}
}

func TestAPageIsFetchedOnceInAChat(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	c := Caller{Kind: "agent", ID: "a", Draft: "chat_1"}
	for _, tc := range []struct {
		control      string
		again, later bool
	}{
		{"", true, true},
		{"public, max-age=3600", true, true},
		{"max-age=30", false, true},
		{"max-age=0, private, must-revalidate", false, true},
		{"no-cache", false, true},
		{"no-store", false, false},
		{"private, no-store", false, false},
	} {
		f := &fetched{now: func() time.Time { return now }}
		key := f.key(t.Context(), c, fetch.Request{URL: "https://x.example/a#b"})
		f.keep(key, fetch.Response{Status: 200, Body: "x", Headers: map[string]string{"Cache-Control": tc.control}})
		f.now = func() time.Time { return now.Add(time.Minute) }
		if _, age, ok := f.find(key, false); ok != tc.again || ok && age != time.Minute {
			t.Errorf("%q again: %v %v", tc.control, ok, age)
		}
		if _, _, ok := f.find(key, true); ok != tc.later {
			t.Errorf("%q goes on: %v", tc.control, ok)
		}
		f.now = func() time.Time { return now.Add(11 * time.Minute) }
		if _, _, ok := f.find(key, true); ok {
			t.Errorf("%q is kept too long", tc.control)
		}
	}
	f := &fetched{}
	key := f.key(t.Context(), c, fetch.Request{URL: "https://x.example/"})
	other := c
	other.Draft = "chat_2"
	if key == f.key(t.Context(), other, fetch.Request{URL: "https://x.example/"}) {
		t.Error("two chats share a page")
	}
	for _, r := range []fetch.Request{{URL: "https://x.example/", Method: "POST"}, {URL: "https://x.example/", Headers: map[string]string{"authorization": "x"}}, {URL: "https://x.example/", Body: "x"}} {
		if f.key(t.Context(), c, r) != "" {
			t.Errorf("%+v is kept", r)
		}
	}
	f.keep(key, fetch.Response{Status: 500})
	if _, _, ok := f.find(key, true); ok {
		t.Error("a failure is kept")
	}
}

func FuzzFetchResult(f *testing.F) {
	f.Add("<h1>a</h1><p>слово</p>", 1, 9000, "a")
	f.Fuzz(func(t *testing.T, body string, offset, room int, heading string) {
		page := fetch.Response{Status: 200, URL: "https://x.example/", Headers: map[string]string{"Content-Type": "text/html"}, Body: strings.ToValidUTF8(strings.Repeat(body, 50), "?"), Encoding: "text"}
		c := Caller{Kind: "agent", Room: 2000 + max(room, 0)%9000}
		h, _, res := readPage(t, c, page, "", readWish{Offset: max(offset, 0) % maxHeld, Heading: heading})
		if h.Next != 0 && h.Next <= h.Offset || strings.ContainsRune(res.Text, '\uFFFD') && !strings.ContainsRune(page.Body, '\uFFFD') && !strings.Contains(page.Body, "&") {
			t.Fatalf("%+v", h)
		}
	})
}
