package host

import (
	"regexp"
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

var userCode = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4,5}\b`)

func TestFinder(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		code  *regexp.Regexp
		want  SignInPage
	}{
		{"a page alone", []string{"open https://example.com/a", "https://example.com/b"}, nil, SignInPage{URL: "https://example.com/a"}},
		{"code on the page's line", []string{"visit https://example.com/device and enter code D082-089F"}, userCode, SignInPage{URL: "https://example.com/device", Code: "D082-089F"}},
		{"code later, in colours", []string{"WXYZ-0000", "  \x1b[94mhttps://example.com/device\x1b[0m", "Enter this code \x1b[90m(expires in 15 minutes)\x1b[0m", "  \x1b[94m6SUP-NSJW3\x1b[0m", "AAAA-BBBB"}, userCode, SignInPage{URL: "https://example.com/device", Code: "6SUP-NSJW3"}},
		{"a code in the address is none", []string{"https://example.com/ABCD-1234"}, userCode, SignInPage{}},
		{"no page", []string{"https://evil.test/ ABCD-1234", "ABCD-1234"}, userCode, SignInPage{}},
	} {
		f, times, got := finder{hosts: []string{"example.com"}, code: c.code}, 0, SignInPage{}
		for _, l := range c.lines {
			if f.line(l) {
				times, got = times+1, f.page
			}
		}
		if got != c.want || times > 1 {
			t.Errorf("%s: %+v, %d times", c.name, got, times)
		}
	}
}

func FuzzFinder(f *testing.F) {
	f.Add("https://example.com/device", "code ABCD-1234")
	f.Add("\x1b[1mhttps://example.com/\x1b[0m ABCD-1234", "")
	f.Fuzz(func(t *testing.T, a, b string) {
		x := finder{hosts: []string{"example.com"}, code: userCode}
		if x.line(a) || x.line(b) {
			if !strings.HasPrefix(x.page.URL, "https://example.com") || !userCode.MatchString(x.page.Code) || len(x.page.Code) > maxUserCode {
				t.Fatalf("%+v", x.page)
			}
		}
	})
}
