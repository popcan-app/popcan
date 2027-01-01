package appmsg

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/apppoststest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var update = flag.Bool("update", false, "rewrite golden files")

type takes func(ctx context.Context, p appposts.Post) error

func (f takes) Take(ctx context.Context, p appposts.Post) error { return f(ctx, p) }

func begin(t *testing.T, to appposts.Taker) *Server {
	t.Helper()
	s := New(to, slog.New(slog.DiscardHandler))
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func send(t *testing.T, s *Server, app, request string) (int, string) {
	t.Helper()
	c, theirs := net.Pipe()
	go s.Take(t.Context(), app, spec.WayMessages, theirs)
	defer func() { _ = c.Close() }()
	go func() { _, _ = io.WriteString(c, request) }()
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func post(path, kind, body string) string {
	return "POST " + path + " HTTP/1.1\r\nHost: popcan.internal:9002\r\nContent-Type: " + kind + "\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
}

func TestWhatTheAppsSent(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.http")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	got := map[string]appposts.Post{}
	for _, file := range files {
		b, err := os.ReadFile(file) //nolint:gosec // testdata
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(file), ".http")
		app, _, _ := strings.Cut(name, "-")
		to := &apppoststest.Taker{}
		if code, answer := send(t, begin(t, to), app, string(b)); code != http.StatusOK || len(to.Posts()) != 1 {
			t.Fatal(name, code, answer, len(to.Posts()))
		}
		got[name] = to.Posts()[0]
	}
	golden := "testdata/posts.json"
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(golden, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b)+"\n" {
		t.Errorf("the posts are not those of %s:\n%s", golden, b)
	}
	important := slices.DeleteFunc(slices.Sorted(maps.Keys(got)), func(s string) bool { return !got[s].Important })
	if !slices.Equal(important, []string{"audiobookshelf-backup-failed", "audiobookshelf-backup-failed-test"}) {
		t.Error(important)
	}
}

func TestForms(t *testing.T) {
	t.Parallel()
	const isJSON, isForm = "application/json", "application/x-www-form-urlencoded"
	for name, c := range map[string]struct {
		path, kind, body string
		code             int
		title, text      string
		important        bool
		link             string
	}{
		"two slashes":                       {path: "//message", kind: isJSON, body: `{"message":"a"}`, code: 200, text: "a"},
		"a charset":                         {path: "/message", kind: "application/json; charset=utf-8", body: `{"message":"a"}`, code: 200, text: "a"},
		"a token that is a name":            {path: "/message?token=films&app=films", kind: isJSON, body: `{"message":"a","app":"films","appid":"films"}`, code: 200, text: "a"},
		"priority as a number":              {path: "/message", kind: isJSON, body: `{"message":"a","priority":8}`, code: 200, text: "a", important: true},
		"priority as text":                  {path: "/message", kind: isJSON, body: `{"message":"a","priority":"10"}`, code: 200, text: "a", important: true},
		"priority in a form":                {path: "/message", kind: isForm, body: "message=a+b&priority=8", code: 200, text: "a b", important: true},
		"priority below":                    {path: "/message", kind: isJSON, body: `{"message":"a","priority":7}`, code: 200, text: "a"},
		"a priority that is none":           {path: "/message", kind: isJSON, body: `{"message":"a","priority":{"a":9}}`, code: 200, text: "a"},
		"a number as text":                  {path: "/message", kind: isJSON, body: `{"title":404,"message":null}`, code: 200, title: "404"},
		"a link in its field goes first":    {path: "/message", kind: isJSON, body: `{"message":"see https://b.example.com/","extras":{"client::notification":{"click":{"url":"https://a.example.com/"}}}}`, code: 200, text: "see https://b.example.com/", link: "https://a.example.com/"},
		"extras of another form":            {path: "/message", kind: isJSON, body: `{"message":"a","extras":[1]}`, code: 200, text: "a"},
		"a failure":                         {path: "/notify", kind: isJSON, body: `{"body":"a","type":"failure"}`, code: 200, text: "a", important: true},
		"a success":                         {path: "/notify", kind: isJSON, body: `{"body":"a","type":"success","urls":"popcan://message"}`, code: 200, text: "a"},
		"the mark as text":                  {path: "/notify/", kind: isJSON, body: `{"body":"a","urls":"popcan://message, popcan://important"}`, code: 200, text: "a", important: true},
		"the mark in a form":                {path: "/notify", kind: isForm, body: "title=t&body=a&urls=popcan%3A%2F%2Fimportant", code: 200, title: "t", text: "a", important: true},
		"the mark counts only in its field": {path: "/notify", kind: isJSON, body: `{"body":"popcan://important"}`, code: 200, text: "popcan://important"},
		"a form that is not UTF-8":          {path: "/message", kind: isForm, body: "message=http%3A%2F%2Fa.example.com%3F%97", code: 200, text: "http://a.example.com?\ufffd", link: "http://a.example.com?\ufffd"},
		"control signs":                     {path: "/message", kind: isJSON, body: `{"title":"a\nb","message":"\u001b[2Jc\u202ed"}`, code: 200, title: "a b", text: "[2Jcd"},

		"no words":            {path: "/message", kind: isJSON, body: `{"title":" \u200b","message":""}`, code: 400},
		"nothing":             {path: "/message", kind: isJSON, body: `null`, code: 400},
		"no object":           {path: "/message", kind: isJSON, body: `["a"]`, code: 400},
		"half a body":         {path: "/message", kind: isJSON, body: `{"message":"a`, code: 400},
		"a form that is none": {path: "/message", kind: isForm, body: "message=%zz", code: 400},
		"another kind":        {path: "/message", kind: "multipart/form-data; boundary=a", body: "--a--", code: 415},
		"another path":        {path: "/message/1", kind: isJSON, body: `{"message":"a"}`, code: 404},
		"a path above":        {path: "/message/../v1/apps", kind: isJSON, body: `{"message":"a"}`, code: 404},
		"too long":            {path: "/message", kind: isJSON, body: `{"message":"` + strings.Repeat("a", MaxBody) + `"}`, code: 413},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			to := &apppoststest.Taker{}
			code, answer := send(t, begin(t, to), "shelf", post(c.path, c.kind, c.body))
			if code != c.code {
				t.Fatal(code, answer)
			}
			got := to.Posts()
			if code != http.StatusOK {
				if len(got) != 0 {
					t.Fatalf("refused and kept: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatal(len(got))
			}
			p := got[0]
			if p.App != "shelf" || p.Kind != appposts.Message || p.Title != c.title || p.Text != c.text || p.Important != c.important {
				t.Errorf("%+v", p)
			}
			if c.link != "" && (len(p.Links) == 0 || p.Links[0].URL != c.link) {
				t.Errorf("%+v", p.Links)
			}
		})
	}
}

func TestNothingIsGivenBack(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	s := begin(t, to)
	if code, _ := send(t, s, "shelf", post("/message", "application/json", `{"message":"a secret"}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	for _, path := range []string{"/message", "/message?token=shelf", "/notify", "/", "/application", "/stream", "/version"} {
		if code, answer := send(t, s, "shelf", "GET "+path+" HTTP/1.1\r\nHost: a\r\n\r\n"); code != http.StatusNotFound && code != http.StatusMethodNotAllowed || strings.Contains(answer, "secret") {
			t.Error(path, code, answer)
		}
	}
}

func TestWhatTheStoreSays(t *testing.T) {
	t.Parallel()
	for _, err := range []error{appposts.ErrFull, appposts.ErrUnavailable, appposts.ErrNoApp, errors.New("the address ben@example.com")} {
		to := &apppoststest.Taker{}
		to.Fail(err)
		code, answer := send(t, begin(t, to), "shelf", post("/message", "application/json", `{"message":"a"}`))
		if code != http.StatusServiceUnavailable || answer != "not kept, try again later\n" {
			t.Error(err, code, answer)
		}
	}
}

func TestAnAppIsAnsweredWithinItsPatience(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := New(takes(func(ctx context.Context, _ appposts.Post) error {
			<-ctx.Done()
			return appposts.ErrUnavailable
		}), slog.New(slog.DiscardHandler))
		defer func() { _ = s.Close() }()
		began := time.Now()
		if code, _ := send(t, s, "shelf", post("/message", "application/json", `{"message":"a"}`)); code != http.StatusServiceUnavailable {
			t.Error(code)
		}
		if took := time.Since(began); took >= 6*time.Second {
			t.Error(took)
		}
	})
}

func TestAnAppThatHangsUpHasSentItAllTheSame(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		kept := make(chan error, 1)
		s := New(takes(func(ctx context.Context, _ appposts.Post) error {
			time.Sleep(time.Second)
			kept <- ctx.Err()
			return nil
		}), slog.New(slog.DiscardHandler))
		defer func() { _ = s.Close() }()
		c, theirs := net.Pipe()
		go s.Take(t.Context(), "shelf", spec.WayMessages, theirs)
		if _, err := io.WriteString(c, post("/message", "application/json", `{"message":"a"}`)); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		if err := <-kept; err != nil {
			t.Error(err)
		}
	})
}

func TestASlowRequestEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		to := &apppoststest.Taker{}
		s := New(to, slog.New(slog.DiscardHandler))
		defer func() { _ = s.Close() }()
		c, theirs := net.Pipe()
		go s.Take(t.Context(), "shelf", spec.WayMessages, theirs)
		go func() { _, _ = io.Copy(io.Discard, c) }()
		began := time.Now()
		_, err := io.WriteString(c, "POST /message HTTP/1.1\r\nHost: a\r\nContent-Length: 60000\r\n\r\n")
		for err == nil && time.Since(began) < time.Hour {
			time.Sleep(time.Second)
			_, err = io.WriteString(c, "a")
		}
		if took := time.Since(began); took > requestTime+2*time.Second || len(to.Posts()) != 0 {
			t.Error(took, len(to.Posts()))
		}
	})
}

func FuzzRead(f *testing.F) {
	for _, kind := range []string{"application/json", "application/x-www-form-urlencoded", ""} {
		f.Add(kind, []byte(`{"title":"a","message":"b","body":"c","urls":["popcan://important"],"priority":"9","extras":{"client::notification":{"click":{"url":"https://example.com"}}}}`))
		f.Add(kind, []byte("title=a&message=b&priority=5&body=%ff&urls=a,b"))
	}
	f.Fuzz(func(t *testing.T, kind string, body []byte) {
		for name, form := range forms {
			p, err := read(form, "shelf", kind, body)
			if err == nil && (p.Check() != nil || p.App != "shelf") {
				t.Fatalf("%s: %+v", name, p)
			}
		}
	})
}
