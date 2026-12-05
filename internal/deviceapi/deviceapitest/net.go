package deviceapitest

import (
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Net struct {
	s         *Server
	mu        sync.Mutex
	uids      []deviceapi.NetUID
	available deviceapi.NetAvailable
	def       string
	defMitm   bool
	subnets   []string
	afterUIDs func()
}

type netState struct {
	deviceapi.NetState
	Available deviceapi.NetAvailable `json:"available"`
	Default   map[string]any         `json:"default"`
}

func ServeNet(s *Server, uids []deviceapi.NetUID, available deviceapi.NetAvailable) *Net {
	n := &Net{s: s, uids: slices.Clone(uids), available: available, def: "direct"}
	s.Handle("net.uids", func(*Call) (any, error) {
		n.mu.Lock()
		out := map[string]any{"uids": slices.Clone(n.uids)}
		hook := n.afterUIDs
		n.mu.Unlock()
		if hook != nil {
			hook()
		}
		return out, nil
	})
	s.Handle("net.state", func(*Call) (any, error) { return n.state(), nil })
	s.Handle("net.isolation.state", func(*Call) (any, error) {
		n.mu.Lock()
		defer n.mu.Unlock()
		return map[string]any{"applied": true, "subnets": slices.Clone(n.subnets)}, nil
	})
	s.Handle("net.default.set", func(c *Call) (any, error) {
		var p struct {
			Route string `json:"route"`
			Mitm  bool   `json:"mitm"`
		}
		if err := decode(c, &p); err != nil || p.Route == "" {
			return nil, bad()
		}
		n.mu.Lock()
		n.def, n.defMitm = p.Route, p.Mitm
		n.mu.Unlock()
		return n.state(), nil
	})
	return n
}

func (n *Net) state() netState {
	st := n.s.State().Net
	n.mu.Lock()
	defer n.mu.Unlock()
	return netState{NetState: st, Available: n.available, Default: map[string]any{"route": n.def, "mitm": n.defMitm}}
}

func (n *Net) Default() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.def
}

func (n *Net) Install(u deviceapi.NetUID) {
	n.mu.Lock()
	n.uids = slices.DeleteFunc(n.uids, func(x deviceapi.NetUID) bool { return x.UID == u.UID })
	n.uids = append(n.uids, u)
	n.mu.Unlock()
	n.s.Emit(deviceapi.EventNetUIDs, deviceapi.NetUIDsEvent{Added: []deviceapi.NetUID{u}, Removed: []int{}})
}

func (n *Net) Remove(uid int) {
	n.mu.Lock()
	n.uids = slices.DeleteFunc(n.uids, func(x deviceapi.NetUID) bool { return x.UID == uid })
	n.mu.Unlock()
	n.s.Emit(deviceapi.EventNetUIDs, deviceapi.NetUIDsEvent{Added: []deviceapi.NetUID{}, Removed: []int{uid}})
}

func (n *Net) SetSubnets(subnets ...string) {
	n.mu.Lock()
	n.subnets = slices.Clone(subnets)
	n.mu.Unlock()
}

func (n *Net) SetAvailable(av deviceapi.NetAvailable) {
	n.mu.Lock()
	n.available = av
	n.mu.Unlock()
	n.s.Emit(deviceapi.EventNetChanged, n.state())
}

func (n *Net) AfterUIDs(f func()) {
	n.mu.Lock()
	n.afterUIDs = f
	n.mu.Unlock()
}
