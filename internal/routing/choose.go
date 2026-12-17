package routing

import (
	"cmp"
	"slices"
)

// Wish is what an app's declaration asks of the network.
type Wish struct {
	Offline bool
	Country string
	Tag     string
	// Otherwise is what happens while no exit fits: block, direct or wait, which blocks too.
	Otherwise string
}

// Offer is an exit the owner connected and described.
type Offer struct {
	ID      string
	Country string
	Tags    []string
	Up      bool
}

const (
	ChosenNone    = ""
	ChosenOffline = "offline"
	ChosenExit    = "exit"
	ChosenDirect  = "direct"
	ChosenBlocked = "blocked"
	ChosenWaiting = "waiting"

	otherwiseDirect = "direct"
	otherwiseWait   = "wait"
)

// Choice is where an app goes by its declaration. A strict one never falls back to the direct way.
type Choice struct {
	Exit   string
	State  string
	Strict bool
}

// Choose picks the exit for a wish: the first that fits among those that are up.
func Choose(w Wish, offers []Offer) Choice {
	if w.Offline {
		return Choice{Exit: ExitBlock, State: ChosenOffline, Strict: true}
	}
	if w.Country == "" && w.Tag == "" {
		return Choice{}
	}
	var fit []Offer
	for _, o := range offers {
		if o.Up && (w.Country == "" || o.Country == w.Country) && (w.Tag == "" || slices.Contains(o.Tags, w.Tag)) {
			fit = append(fit, o)
		}
	}
	strict := w.Otherwise != otherwiseDirect
	if len(fit) > 0 {
		best := slices.MinFunc(fit, func(a, b Offer) int { return cmp.Compare(a.ID, b.ID) })
		return Choice{Exit: best.ID, State: ChosenExit, Strict: strict}
	}
	switch w.Otherwise {
	case otherwiseDirect:
		return Choice{Exit: ExitDirect, State: ChosenDirect}
	case otherwiseWait:
		return Choice{Exit: ExitBlock, State: ChosenWaiting, Strict: true}
	}
	return Choice{Exit: ExitBlock, State: ChosenBlocked, Strict: true}
}
