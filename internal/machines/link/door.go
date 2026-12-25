package link

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/device"
)

const (
	maxWaiting = 32
	maxFrom    = 4
	maxSockets = 64
	hello      = 5 * time.Second
	silent     = 30 * time.Second
)

// door counts the WebSockets, first of all those of whom WireGuard has said nothing yet.
type door struct {
	mu      sync.Mutex
	open    int
	waiting map[netip.Addr]int
	asking  int
}

func (d *door) enter(from netip.Addr) (known, left func(), ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asking >= maxWaiting || d.waiting[from] >= maxFrom || d.open >= maxSockets {
		return nil, nil, false
	}
	if d.waiting == nil {
		d.waiting = map[netip.Addr]int{}
	}
	d.open++
	d.asking++
	d.waiting[from]++
	known = sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.asking--
		if d.waiting[from]--; d.waiting[from] == 0 {
			delete(d.waiting, from)
		}
	})
	return known, sync.OnceFunc(func() {
		known()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.open--
	}), true
}

func remote(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, _ := netip.ParseAddr(host)
	return a.Unmap()
}

// ServeHTTP is for wire.LinkPath at the panel's address. It needs no session: nobody gets further than one packet
// without the main machine's key, and nobody stays without a key that is let in.
func (m *Main) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !m.busy() {
		http.NotFound(w, r)
		return
	}
	from := m.o.From(r)
	known, left, ok := m.door.enter(from)
	if !ok {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	defer left()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	s := newSocket(ws, from, r.RemoteAddr)
	s.passed = known
	m.mu.Lock()
	if m.ended {
		m.mu.Unlock()
		_ = ws.CloseNow()
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	unknown := time.AfterFunc(m.o.hello, func() {
		if !s.known.Load() {
			_ = ws.CloseNow()
		}
	})
	defer unknown.Stop()
	_ = s.run(m.ctx, m.ways, silent, func(p []byte) error {
		if kind(p) != device.MessageInitiationType || len(p) != device.MessageInitiationSize || !m.macs.CheckMAC1(p) {
			return errPacket
		}
		return nil
	})
}
