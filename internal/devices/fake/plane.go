package fake

import (
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/netplan"
)

type plane struct {
	mu    sync.Mutex
	cur   netplan.Sidecar
	lists []netplan.BlocklistRef
}

func (p *plane) Apply(s netplan.Sidecar) (netplan.Applied, error) {
	if err := s.Validate(); err != nil {
		return netplan.Applied{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.Generation < p.cur.Generation {
		return netplan.Applied{}, netplan.ErrStale
	}
	p.cur = s
	return netplan.Applied{Generation: s.Generation}, nil
}

func (p *plane) PutBlocklist(ref netplan.BlocklistRef, _ []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lists = append(slices.DeleteFunc(p.lists, func(x netplan.BlocklistRef) bool { return x.ID == ref.ID }), ref)
	return nil
}

func (p *plane) State() netplan.State {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := netplan.State{Generation: p.cur.Generation, Listeners: p.cur.Listeners, Blocklists: append([]netplan.BlocklistRef{}, p.lists...)}
	if st.Generation > 0 {
		st.Egress, st.Guard = p.cur.Egress.Addr, slices.Clone(p.cur.Guard)
		st.Policy, st.UIDs = p.cur.Prints()
	}
	return st
}
