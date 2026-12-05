package telephony

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"+1 (555) 010-1":    "+15550101",
		"79001234567":       "+79001234567",
		" +44 7700 900456 ": "+447700900456",
		"Greenleaf":         "Greenleaf",
		"G-Leaf\u202e":      "G-Leaf",
		"12345":             "12345",
		"":                  "",
		"12":                "",
		"+1234567890123456": "",
		"\x00\x01":          "",
		"Very Long Sender Name That Goes On And On": "Very Long Sender Name That Goes",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzNormalize(f *testing.F) {
	for _, s := range []string{"+1 555", "abc", "\xff", "++1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if n := Normalize(s); len(n) > 40 {
			t.Fatalf("too long: %q", n)
		}
	})
}
