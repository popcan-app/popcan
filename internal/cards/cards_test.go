package cards

import (
	"strings"
	"testing"
)

func TestHTML(t *testing.T) {
	if len(names) != 12 {
		t.Fatal(names)
	}
	for _, n := range names {
		html, ok := HTML(n)
		if !ok || !strings.HasPrefix(strings.ToLower(html), "<!doctype html>") {
			t.Fatalf("%s: %v %.40q", n, ok, html)
		}
	}
	for _, n := range []string{"", "missing", "../cards", ".keep", "widget-preview.html", "../static/widget-preview"} {
		if html, ok := HTML(n); ok || html != "" {
			t.Fatalf("%q served", n)
		}
	}
}
