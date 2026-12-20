package widgetdef

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCleanPathMatchesTheKit(t *testing.T) {
	cases := map[string]string{
		"M0 0L10 10Z":                            "M0 0L10 10Z",
		"m10,20 30,40":                           "m10 20l30 40",
		"M10 20 30 40":                           "M10 20L30 40",
		"M0 0C1 2 3 4 5 6 7 8 9 10 11 12":        "M0 0C1 2 3 4 5 6 7 8 9 10 11 12",
		"M0 0a10 10 0 1120 20":                   "M0 0a10 10 0 1 1 20 20",
		"M.5.5l-.25-.75":                         "M.5.5l-.25-.75",
		"M1.005 0.125 L 2.675 -0.004":            "M1 .13L2.67 0",
		"M0.125 0.375 -0.125 1.115 -0.375 0.625": "M.13.38L-.13 1.11-.38.63",
		"M 1e2 1E-1 h 1. v +3":                   "M100 .1h1v3",
		" \t\nM0 0\fz,":                          "M0 0z",
		"M0 0zm5 5":                              "M0 0zm5 5",
		"M1e-400 0":                              "M0 0",
	}
	for in, want := range cases {
		got, ok := CleanPath(in)
		if !ok || got != want {
			t.Errorf("CleanPath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestCleanPathAgreesWithTheKitVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/path-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors [][2]*string
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for _, v := range vectors {
		got, ok := CleanPath(*v[0])
		switch {
		case v[1] == nil && ok:
			t.Errorf("CleanPath(%q) = %q; the kit refuses it", *v[0], got)
		case v[1] != nil && (!ok || got != *v[1]):
			t.Errorf("CleanPath(%q) = %q, %v; the kit gives %q", *v[0], got, ok, *v[1])
		case ok:
			accepted++
		}
	}
	if len(vectors) < 2000 || accepted < 400 {
		t.Errorf("%d vectors, %d accepted", len(vectors), accepted)
	}
}

func TestCleanPathRefuses(t *testing.T) {
	for _, in := range []string{
		"", " ", "L0 0", "M0", "M0 0 L", "M0 0 X1 1", "M0 0z5", "M10001 0", "M-10001 0", "M1e400 0",
		"M0 0a-1 1 0 0 0 1 1", "M0 0a1 1 0 2 0 1 1", "M0 0a1 1 0 0", "M0 0", "M0\v0", "M0 0 ", "M1..", "M+ 1",
		"M0 0" + strings.Repeat(" ", MaxDrawChars),
	} {
		if got, ok := CleanPath(in); ok {
			t.Errorf("CleanPath(%q) = %q, want a refusal", in, got)
		}
	}
	if _, ok := CleanPath("M0 0" + strings.Repeat("l1 1", MaxDrawChars/2)); ok {
		t.Error("more than 2048 commands passed")
	}
}

func FuzzCleanPath(f *testing.F) {
	for _, s := range []string{"M0 0L10 10Z", "m1.5-2a3 3 0 1 0 4 4", "M.5.5.5.5", "M1e3 1e-3c1 2 3 4 5 6"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, d string) {
		out, ok := CleanPath(d)
		if !ok {
			return
		}
		if out == "" || (out[0] != 'M' && out[0] != 'm') || strings.ContainsAny(out, "\t\n\r\f,") {
			t.Fatalf("CleanPath(%q) = %q", d, out)
		}
		again, ok := CleanPath(out)
		if !ok || again != out {
			t.Fatalf("CleanPath(%q) = %q, then %q, %v", d, out, again, ok)
		}
	})
}
