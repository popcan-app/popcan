package routing

import "testing"

func TestChoose(t *testing.T) {
	offers := []Offer{
		{ID: "wg-b", Country: "DE", Tags: []string{"home"}, Up: true},
		{ID: "wg-a", Country: "DE", Up: true},
		{ID: "wg-c", Country: "FR", Tags: []string{"home"}},
	}
	for _, c := range []struct {
		name string
		w    Wish
		want Choice
	}{
		{"nothing asked", Wish{}, Choice{}},
		{"offline", Wish{Offline: true}, Choice{Exit: ExitBlock, State: ChosenOffline, Strict: true}},
		{"first that fits", Wish{Country: "DE"}, Choice{Exit: "wg-a", State: ChosenExit, Strict: true}},
		{"country and tag", Wish{Country: "DE", Tag: "home", Otherwise: "direct"}, Choice{Exit: "wg-b", State: ChosenExit}},
		{"the fitting one is down", Wish{Country: "FR"}, Choice{Exit: ExitBlock, State: ChosenBlocked, Strict: true}},
		{"down and waiting", Wish{Country: "FR", Otherwise: "wait"}, Choice{Exit: ExitBlock, State: ChosenWaiting, Strict: true}},
		{"down and direct", Wish{Country: "FR", Otherwise: "direct"}, Choice{Exit: ExitDirect, State: ChosenDirect}},
	} {
		if got := Choose(c.w, offers); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
