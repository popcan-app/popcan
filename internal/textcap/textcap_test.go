package textcap

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClean(t *testing.T) {
	for _, c := range []struct {
		in, want string
		n        int
	}{
		{"  hi  ", "hi", 10},
		{"a\x00b\x1bc", "abc", 10},
		{"line\nnext", "line\nnext", 20},
		{"abcdef", "abc", 3},
		{"\xff\xfe", "�", 5},
		{"ééé", "éé", 2},
		{"a\u202eb\u2066c\u2069", "abc", 10},
	} {
		if got := Clean(c.in, c.n); got != c.want {
			t.Errorf("Clean(%q,%d)=%q want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestLineAndList(t *testing.T) {
	if got := Line(" a \n b\tc ", 10); got != "a b c" {
		t.Fatal(got)
	}
	if got := Line("a \x01 \u202e b\x00c\rd", 10); got != "a bc d" {
		t.Fatalf("%q", got)
	}
	got := List([]string{"x", "", " y ", "z"}, 2, 5)
	if strings.Join(got, ",") != "x,y" {
		t.Fatal(got)
	}
	if !Valid("ok", 2) || Valid("long", 2) || Valid("a\x00", 5) {
		t.Fatal("Valid")
	}
}

func FuzzClean(f *testing.F) {
	f.Add("hello\x00world", 5)
	f.Add("\u202e\xff", 100)
	f.Fuzz(func(t *testing.T, s string, n int) {
		n = max(n%500+1, 1)
		out := Clean(s, n)
		if !utf8.ValidString(out) || utf8.RuneCountInString(out) > n {
			t.Fatalf("bad output for %q", s)
		}
		if l := Line(s, n); utf8.RuneCountInString(l) > n || strings.Join(strings.Fields(l), " ") != l || Line(l, n) != l {
			t.Fatalf("%q is not one line of single spaces: %q", s, l)
		}
	})
}
