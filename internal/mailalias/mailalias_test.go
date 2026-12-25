package mailalias

import (
	"bytes"
	"strings"
	"testing"
)

func TestSlugAndLocal(t *testing.T) {
	cases := map[string]string{
		"Greenleaf Market":            "greenleaf",
		"https://shop.example.com/x":  "example",
		"www.parcelo.co.uk":           "parcelo",
		"":                            "",
		"!!!":                         "",
		strings.Repeat("abc", 30):     strings.Repeat("abc", 30)[:20],
		"Test-Shop":                   "test",
		"\u202eevil\u202c site":       "evil",
		"<script>alert(1)</script>.x": "scriptalert1script",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	r := bytes.NewReader(bytes.Repeat([]byte{7, 200, 13, 42, 99}, 40))
	for _, naming := range []string{NamingSite, NamingWords, NamingLetters, "unknown"} {
		l, err := Local(naming, "Greenleaf Market", r)
		if err != nil || !validLocal(l) {
			t.Fatalf("%s: %q %v", naming, l, err)
		}
		switch naming {
		case NamingSite:
			if !strings.HasPrefix(l, "greenleaf.") || len(l) != len("greenleaf.")+4 {
				t.Errorf("site naming %q", l)
			}
		case NamingLetters:
			if len(l) != 12 {
				t.Errorf("letters %q", l)
			}
		case NamingWords:
			if strings.Count(l, ".") != 1 {
				t.Errorf("words %q", l)
			}
		}
	}
	if _, err := Local(NamingLetters, "", bytes.NewReader(nil)); err == nil {
		t.Fatal("empty randomness accepted")
	}
	if _, err := Local(NamingSite, "", bytes.NewReader(bytes.Repeat([]byte{255}, 1000))); err == nil {
		t.Fatal("biased randomness never rejected")
	}
}

func TestDomains(t *testing.T) {
	got := ParseDomains("Alias.Example, @mail.example.org;bad_domain 127.0.0.1 alias.example .x x. a..b example " + strings.Repeat("a", 64) + ".example")
	if strings.Join(got, ",") != "alias.example,mail.example.org" {
		t.Fatalf("domains %v", got)
	}
	var many []string
	for i := range 20 {
		many = append(many, strings.Repeat("d", i+1)+".example")
	}
	if len(ParseDomains(strings.Join(many, ","))) != MaxDomains {
		t.Fatal("domain cap")
	}
	same := [][2]string{{"track.shop.example.com", "example.com"}, {"mail.parcelo.co.uk", "parcelo.co.uk"}, {"Example.COM", "www.example.com"}}
	for _, c := range same {
		if !SameSite(c[0], c[1]) {
			t.Errorf("%v should match", c)
		}
	}
	other := [][2]string{{"deals.example.org", "example.com"}, {"evil.co.uk", "parcelo.co.uk"}, {"", "example.com"}, {"example.com", ""}, {"10.0.0.1", "10.0.0.1"}}
	for _, c := range other {
		if SameSite(c[0], c[1]) {
			t.Errorf("%v should not match", c)
		}
	}
	if Domain("A@Shop.Example") != "shop.example" || Domain("nobody") != "" {
		t.Fatal("domain of address")
	}
	if SiteDomain("user:pw@shop.example.com:8080/path") != "shop.example.com" || SiteDomain("Greenleaf Market") != "" {
		t.Fatal("site domain")
	}
}

func FuzzSiteDomain(f *testing.F) {
	for _, s := range []string{"https://shop.example.com/x", "Greenleaf Market", "a@b.example:25", "\x00", "xn--e1a.example"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d := SiteDomain(s)
		if d != "" && (!validHost(d) || SiteDomain(d) != d) {
			t.Fatalf("SiteDomain(%q) = %q is not stable", s, d)
		}
		for _, x := range ParseDomains(s) {
			if !validHost(x) {
				t.Fatalf("ParseDomains returned %q", x)
			}
		}
		if sl := Slug(s); len(sl) > maxSlug {
			t.Fatalf("slug %q too long", sl)
		}
		_ = SameSite(s, s)
	})
}

func validLocal(local string) bool {
	if local == "" || len(local) > 64 || local[0] == '.' || local[len(local)-1] == '.' || strings.Contains(local, "..") {
		return false
	}
	for i := 0; i < len(local); i++ {
		c := local[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
