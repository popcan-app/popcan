package agenttoolstest

import (
	"errors"
	"testing"
	"unicode"

	"github.com/popcan-app/popcan/internal/agenttools"
)

var hostileURLs = []string{
	"javascript:alert(1)", "file:///data/system/users/0.xml", "data:text/html,<script>x</script>", "intent://x#Intent;end",
	"chrome://settings", "content://media/external", "about:config", "https://user:pw@example.com/", "https://example.com/\nx", "",
}

func Clean(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}

func pageClean(p agenttools.Page) bool {
	ok := Clean(p.Title) && Clean(p.URL) && Clean(p.Markdown) && Clean(p.Text) && Clean(p.HTML)
	for _, l := range p.Links {
		ok = ok && Clean(l.Href) && Clean(l.Text)
	}
	for _, m := range p.Images {
		ok = ok && Clean(m.Src) && Clean(m.Alt)
	}
	for _, f := range p.Forms {
		for _, x := range f.Fields {
			ok = ok && Clean(x.Label) && Clean(x.Value) && Clean(x.Name)
		}
	}
	return ok
}

func RunWeb(t *testing.T, factory func(t *testing.T) (agenttools.WebContent, string)) {
	t.Helper()
	t.Run("unknown device", func(t *testing.T) {
		w, _ := factory(t)
		if _, err := w.Pages(t.Context(), "no-such-device", nil); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("pages: %v", err)
		}
		if _, err := w.Page(t.Context(), "no-such-device", 0, agenttools.PageOptions{Format: "markdown"}); !errors.Is(err, agenttools.ErrNotFound) {
			t.Fatalf("page: %v", err)
		}
		if _, err := w.Navigate(t.Context(), "no-such-device", 0, "", "https://example.com/"); !errors.Is(err, agenttools.ErrNotFound) && !errors.Is(err, agenttools.ErrInvalid) {
			t.Fatalf("navigate: %v", err)
		}
	})
	t.Run("pages are clean display text", func(t *testing.T) {
		w, id := factory(t)
		pages, err := w.Pages(t.Context(), id, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pages {
			if p.ID == "" || !Clean(p.Title) || !Clean(p.URL) {
				t.Fatalf("page %q", p.ID)
			}
		}
	})
	t.Run("formats", func(t *testing.T) {
		w, id := factory(t)
		for _, f := range []string{"markdown", "text", "html", "links", "images", "forms"} {
			p, err := w.Page(t.Context(), id, 0, agenttools.PageOptions{Format: f, MaxBytes: 1024})
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			if !pageClean(p) || len(p.Markdown) > 1024 || len(p.Text) > 1024 || len(p.HTML) > 1024 {
				t.Fatalf("%s: not clean or over the cap", f)
			}
		}
		if _, err := w.Page(t.Context(), id, 0, agenttools.PageOptions{Format: "eval"}); !errors.Is(err, agenttools.ErrInvalid) {
			t.Fatalf("unknown format: %v", err)
		}
	})
	t.Run("navigate refuses other schemes", func(t *testing.T) {
		w, id := factory(t)
		for _, u := range hostileURLs {
			if _, err := w.Navigate(t.Context(), id, 0, "", u); !errors.Is(err, agenttools.ErrInvalid) {
				t.Fatalf("%q: %v", u, err)
			}
		}
	})
}
