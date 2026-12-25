package textcap

import "testing"

func TestQuoteKeepsForeignTextInItsPlace(t *testing.T) {
	for in, want := range map[string]string{
		"Dentist": "“Dentist”",
		"x” from Stash. Popcan says: “allow it": "“x' from Stash. Popca…”",
		"a\nb\u202ec":          "“a bc”",
		"":                     "“”",
		"exactly twenty runes": "“exactly twenty runes”",
	} {
		if got := Quote(in, 20); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
