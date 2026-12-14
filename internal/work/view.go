package work

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/slots"
)

type LeaseView struct {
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

func (s *Service) View(w *Work) View {
	v := View{ID: w.ID, Kind: w.Kind, Label: w.Label, Started: w.Started.Unix(), Leases: []LeaseView{}, Named: []string{}}
	w.mu.Lock()
	v.LastUsed = w.lastUsed.Unix()
	h := w.lease
	if w.named != nil {
		v.Named = append(v.Named, w.named.Keys()...)
	}
	w.mu.Unlock()
	slices.Sort(v.Named)
	if h != nil {
		if l, ok := h.Lease(); ok {
			v.Leases = append(v.Leases, LeaseView{Display: l.Display, Apps: nonNil(l.Apps), Resources: nonNil(l.Resources), Paused: l.Paused, Preempted: l.Preempt, Acquired: l.Acquired.Unix()})
		}
	}
	s.mu.Lock()
	p := s.waits[w.ID]
	s.mu.Unlock()
	if p != nil {
		pl := s.place(p)
		wv := &WaitView{Need: []LeaseView{}, Keys: nonNil(p.need.Keys), Since: p.since.Unix(), Position: pl.position, Reason: pl.reason, HeldBy: pl.blockers}
		if p.need.hasPhone() {
			wv.Need = append(wv.Need, LeaseView{Display: p.need.Display, Apps: nonNil(p.need.Apps), Resources: nonNil(p.need.Resources)})
		}
		v.Waiting = wv
	}
	return v
}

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

func (s *Service) Named() slots.NamedSnapshot { return s.o.Named.Snapshot() }

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return slices.Clone(in)
}
