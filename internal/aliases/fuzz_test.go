package aliases

import (
	"strings"
	"testing"
)

func FuzzWords(f *testing.F) {
	for _, s := range []string{"Used on https://www.shop.example/a", "a@shop.example", "shop.example.", "..", "\xff.example", "Bill <b@shop.example>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if names(s, "shop.example") && !strings.Contains(strings.ToLower(s), "shop.example") {
			t.Fatalf("%q names the site", s)
		}
		if at, ok := address(s); ok && (strings.ContainsAny(at, " \r\n<>") || !strings.Contains(at, "@")) {
			t.Fatalf("%q is an address", at)
		}
		if l := label(s); l == "" || len(l) > 20 || prefix.ReplaceAllString(l, "-") != l {
			t.Fatalf("%q is a label", l)
		}
	})
}
