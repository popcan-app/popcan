package agent

import "testing"

func TestFits(t *testing.T) {
	cases := []struct {
		name                  string
		busy, limit           int
		owner, external, want bool
	}{
		{"a free place", 1, 2, false, false, true},
		{"the limit is reached", 2, 2, false, false, false},
		{"the owner may go one above", 2, 2, true, false, true},
		{"but not two", 3, 2, true, false, false},
		{"an external agent counts twice", 1, 2, false, true, false},
		{"the owner's external agent fits one above", 1, 2, true, true, true},
		{"one chat always runs", 0, 1, false, true, true},
		{"a limit of one", 1, 1, false, false, false},
		{"the owner on a limit of one", 1, 1, true, false, true},
	}
	for _, c := range cases {
		if got := fits(c.busy, c.limit, c.owner, c.external); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
