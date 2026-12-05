package page

import "testing"

func TestCursor(t *testing.T) {
	c := Cursor{At: 1700000000, ID: "inb_abc"}
	got, ok := Parse(c.String())
	if !ok || got != c {
		t.Fatalf("round trip: %v %v", got, ok)
	}
	if s, ok := Parse(""); !ok || s != Start() {
		t.Fatal("empty cursor is the start")
	}
	for _, bad := range []string{"x", "zz.", "!!.a", "1.a b", "1.\x00"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("Parse(%q) ok", bad)
		}
	}
	for in, want := range map[int]int{0: 50, -1: 50, 10: 10, 1000: 200} {
		if Limit(in) != want {
			t.Errorf("Limit(%d)", in)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("1.a")
	f.Add("")
	f.Add("zzzzzzzzzzzzzzz.x")
	f.Fuzz(func(t *testing.T, s string) {
		c, ok := Parse(s)
		if ok && s != "" {
			if back, ok2 := Parse(c.String()); !ok2 || back != c {
				t.Fatalf("not stable: %q", s)
			}
		}
	})
}
