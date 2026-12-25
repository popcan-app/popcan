package portal

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/link"
)

func TestOrigin(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"https://popcan.app", "https://popcan.app", true},
		{"https://popcan.app/", "https://popcan.app", true},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080", true},
		{"http://portal.test", "http://portal.test", true},
		{"http://popcan.app", "", false},
		{"https://popcan.app/x", "", false},
		{"https://user@popcan.app", "", false},
		{"https://popcan.app?x=1", "", false},
		{"ftp://popcan.app", "", false},
		{"", "", false},
		{"popcan.app", "", false},
	}
	for _, tc := range tests {
		got, err := origin(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("origin(%q) = %q, %v", tc.in, got, err)
		}
	}
}

func TestAgainstEdge(t *testing.T) {
	edge := contractstest.NewEdge(contractstest.Config{})
	srv := httptest.NewServer(edge)
	t.Cleanup(srv.Close)
	c := New(contractstest.Epoch)
	ctx := t.Context()

	if _, err := c.Bundle(ctx, srv.URL); !errors.Is(err, link.ErrNoService) {
		t.Fatalf("empty edge: %v", err)
	}
	raw, err := contractstest.Seal(contractstest.Bundle(4))
	if err != nil {
		t.Fatal(err)
	}
	edge.SetBundle(4, raw)
	got, err := c.Bundle(ctx, srv.URL)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("bundle: %v", err)
	}

	me, err := contractstest.Identity(1)
	if err != nil {
		t.Fatal(err)
	}
	st, err := contractstest.Seal(contractstest.State(me.ID(), 1))
	if err != nil {
		t.Fatal(err)
	}
	edge.SetState(me.ID(), st)
	got, err = c.State(ctx, srv.URL, me)
	if err != nil || string(got) != string(st) {
		t.Fatalf("state: %v", err)
	}
	other, _ := contractstest.Identity(2)
	if got, err := c.State(ctx, srv.URL, other); err != nil || got != nil {
		t.Fatalf("no state yet: %v", err)
	}
}

func TestTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", bundle.MaxEnvelope+10)))
	}))
	t.Cleanup(srv.Close)
	if _, err := New(contractstest.Epoch).Bundle(t.Context(), srv.URL); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestRefusalMapping(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		header string
		check  func(error) bool
	}{
		{"429 with body", 429, `{"serverTime":"2026-12-05T10:00:00Z","error":"rate_limited","retryAfter":120}`, "", func(err error) bool {
			var b *link.Busy
			return errors.As(err, &b) && b.After == 2*time.Minute
		}},
		{"503 header only", 503, "", "60", func(err error) bool {
			var b *link.Busy
			return errors.As(err, &b) && b.After == time.Minute
		}},
		{"503 hostile header", 503, "", "99999999999", func(err error) bool {
			var b *link.Busy
			return errors.As(err, &b) && b.After == 0
		}},
		{"409", 409, "", "", func(err error) bool { return errors.Is(err, link.ErrMerged) }},
		{"410", 410, "", "", func(err error) bool { return errors.Is(err, link.ErrDeleted) }},
		{"500", 500, "", "", func(err error) bool { return errors.Is(err, ErrStatus) }},
		{"redirect not followed", 302, "", "", func(err error) bool { return errors.Is(err, link.ErrNoService) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				if tc.status == 302 {
					w.Header().Set("Location", "http://127.0.0.1:1/elsewhere")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)
			if _, err := New(contractstest.Epoch).Bundle(t.Context(), srv.URL); !tc.check(err) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAssetRefusals(t *testing.T) {
	body := []byte("\x89PNG\r\n\x1a\npayload")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	c := New(contractstest.Epoch)
	c.HTTP = srv.Client()
	sum := sha256.Sum256(body)
	good := bundle.Asset{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body)), URL: srv.URL + "/a"}
	if raw, err := c.Asset(t.Context(), good, 1024); err != nil || string(raw) != string(body) {
		t.Fatalf("good asset: %v", err)
	}
	tests := []struct {
		name  string
		edit  func(*bundle.Asset)
		limit int64
		want  error
	}{
		{"wrong hash", func(a *bundle.Asset) { a.SHA256 = strings.Repeat("0", 64) }, 1024, ErrAsset},
		{"claims smaller", func(a *bundle.Asset) { a.Size-- }, 1024, ErrAsset},
		{"claims larger", func(a *bundle.Asset) { a.Size++ }, 1024, ErrAsset},
		{"over the cap", func(*bundle.Asset) {}, 4, ErrTooLarge},
		{"plain http", func(a *bundle.Asset) { a.URL = strings.Replace(a.URL, "https", "http", 1) }, 1024, ErrOrigin},
		{"user info", func(a *bundle.Asset) { a.URL = strings.Replace(a.URL, "https://", "https://u:p@", 1) }, 1024, ErrOrigin},
	}
	for _, tc := range tests {
		a := good
		tc.edit(&a)
		if _, err := c.Asset(t.Context(), a, tc.limit); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if !errors.Is(ErrAsset, link.ErrDocument) {
		t.Fatal("asset mismatch must count as a refused document")
	}
}

func TestRequestsSayNothingAboutTheServer(t *testing.T) {
	var got []*http.Request
	raw, err := contractstest.Seal(contractstest.Bundle(4))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	c := New(contractstest.Epoch)
	for range 2 {
		if _, err := c.Bundle(t.Context(), srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range got {
		if r.URL.RawQuery != "" || r.ContentLength > 0 || r.UserAgent() != "Popcan" {
			t.Errorf("%s %d %q", r.URL, r.ContentLength, r.UserAgent())
		}
		for name := range r.Header {
			if name != "User-Agent" && name != "Accept" && name != "Accept-Encoding" {
				t.Errorf("header %s", name)
			}
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d requests", len(got))
	}
}

func FuzzRetryHeader(f *testing.F) {
	for _, s := range []string{"", "60", "-1", "9999999", "1e3", " 5"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		h := http.Header{}
		h.Set("Retry-After", v)
		if d := retryHeader(h); d < 0 || d > 7*24*time.Hour {
			t.Fatalf("retry %v", d)
		}
	})
}
