package attempts

import "testing"

func TestOnlyIPv6VisitorsHaveAWiderNeighbourhood(t *testing.T) {
	t.Parallel()
	for visitor, want := range map[string]string{
		"2001:db8:1:5ff::/64": "2001:db8:1:500::/56",
		"2001:db8:1::/48":     "",
		"203.0.113.0/24":      "",
		"192.0.2.1":           "",
		"":                    "",
	} {
		if got := near(visitor); got != want {
			t.Errorf("%q is in %q, want %q", visitor, got, want)
		}
	}
}
