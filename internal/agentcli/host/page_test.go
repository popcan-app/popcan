package host

import (
	"strings"
	"testing"
)

func TestPageIn(t *testing.T) {
	hosts := []string{"example.com"}
	for line, want := range map[string]string{
		"visit: https://example.com/a?b=c&d=e":                "https://example.com/a?b=c&d=e",
		"\x1b[1mhttps://example.com/a\x1b[0m":                 "",
		"<https://example.com/a>":                             "https://example.com/a",
		"https://evil.test/ https://example.com/b":            "https://example.com/b",
		"https://example.com.evil.test/a":                     "",
		"https://example.com@evil.test/a":                     "",
		"https://me@example.com/a":                            "",
		"https://example.com:444/a":                           "",
		"http://example.com/a":                                "",
		"javascript:alert(1)//https://example.com/a":          "",
		"https://example.com/" + strings.Repeat("a", maxPage): "",
		"no page here":                                        "",
	} {
		if got := pageIn(line, hosts); got != want {
			t.Errorf("%.60q: %q, want %q", line, got, want)
		}
	}
}

func FuzzPageIn(f *testing.F) {
	f.Add("https://example.com/a?b=c")
	f.Fuzz(func(t *testing.T, line string) {
		if p := pageIn(line, []string{"example.com"}); p != "" && !strings.HasPrefix(p, "https://example.com") {
			t.Fatal(p)
		}
	})
}
