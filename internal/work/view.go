package work

import (
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/slots"
)

type LeaseView struct {
	Device    string           `json:"device"`
	Display   int              `json:"display"`
	Apps      []string         `json:"apps"`
	Resources []slots.Resource `json:"resources"`
	Paused    bool             `json:"paused"`
	Preempted bool             `json:"preempted"`
	Acquired  int64            `json:"acquired"`
}

type WaitView struct {
	Need     []LeaseView    `json:"need" doc:"Everything the work waits for, granted together"`
	Keys     []string       `json:"keys"`
	Device   string         `json:"device,omitempty" doc:"The device queue it stands in now; empty while it waits for server-level keys"`
	Since    int64          `json:"since"`
	Position int            `json:"position"`
	Reason   string         `json:"reason,omitempty"`
	HeldBy   []slots.Holder `json:"heldBy"`
}

type View struct {
	ID       string      `json:"id"`
	Kind     Kind        `json:"kind" enum:"chat,run,task,mcp"`
	Label    string      `json:"label"`
	Started  int64       `json:"started"`
	LastUsed int64       `json:"lastUsed"`
	Leases   []LeaseView `json:"leases"`
	Named    []string    `json:"named"`
	Waiting  *WaitView   `json:"waiting,omitempty"`
}

// View is what the work holds and waits for right now.
func (s *Service) View(w *Work) View {
	v := View{ID: w.ID, Kind: w.Kind, Label: w.Label, Started: w.Started.Unix(), Leases: []LeaseView{}, Named: []string{}}
	w.mu.Lock()
	v.LastUsed = w.lastUsed.Unix()
	leases := maps.Clone(w.leases)
	if w.named != nil {
		v.Named = append(v.Named, w.named.Keys()...)
	}
	w.mu.Unlock()
	slices.Sort(v.Named)
	for _, dev := range sortedKeys(leases) {
		l, ok := leases[dev].Lease()
		if !ok {
			continue
		}
		v.Leases = append(v.Leases, LeaseView{Device: dev, Display: l.Display, Apps: nonNil(l.Apps), Resources: nonNil(l.Resources), Paused: l.Paused, Preempted: l.Preempt, Acquired: l.Acquired.Unix()})
	}
	s.mu.Lock()
	p := s.waits[w.ID]
	s.mu.Unlock()
	if p != nil {
		pl := s.place(p)
		wv := &WaitView{Need: []LeaseView{}, Keys: nonNil(p.need.Keys), Device: pl.device, Since: p.since.Unix(), Position: pl.position, Reason: pl.reason, HeldBy: pl.blockers}
		for _, d := range p.need.Devices {
			wv.Need = append(wv.Need, LeaseView{Device: d.Device, Display: d.Display, Apps: nonNil(d.Apps), Resources: nonNil(d.Resources)})
		}
		v.Waiting = wv
	}
	return v
}

// List shows every live work, oldest first.
func (s *Service) List() []View {
	s.mu.Lock()
	ws := make([]*Work, 0, len(s.works))
	for _, w := range s.works {
		ws = append(ws, w)
	}
	s.mu.Unlock()
	slices.SortFunc(ws, func(a, b *Work) int {
		if c := a.Started.Compare(b.Started); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	out := make([]View, 0, len(ws))
	for _, w := range ws {
		out = append(out, s.View(w))
	}
	return out
}

// Named is the queue of server-level resources.
func (s *Service) Named() slots.NamedSnapshot { return s.o.Named.Snapshot() }

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return slices.Clone(in)
}
