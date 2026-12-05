package ids

import "testing"

func TestNew(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := New("x_")
		if !Valid(id, "x_") || seen[id] {
			t.Fatalf("bad or duplicate id %q", id)
		}
		seen[id] = true
	}
	for _, bad := range []string{"", "x_", "y_aaaaaaaaaaaaaaaa", "x_AAAAAAAAAAAAAAAA", "x_aaaaaaaaaaaaaaa1"} {
		if Valid(bad, "x_") {
			t.Errorf("Valid(%q)", bad)
		}
	}
}
