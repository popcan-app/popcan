package machinetest

import (
	"cmp"
	"context"
	"crypto/rand"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Desk is a wire.Desk that remembers nothing after the test.
type Desk struct {
	// PhoneElsewhere is what a machine that comes back is told.
	PhoneElsewhere atomic.Bool

	clock *Clock
	hello wire.Hello
	term  wire.Term

	mu      sync.Mutex
	codes   map[wire.Key]*opened
	joined  []wire.Peer
	changed chan struct{}
}

type opened struct {
	peer wire.Peer
	by   wire.Key
	got  wire.Joined
}

var _ wire.Desk = (*Desk)(nil)

func NewDesk(main wire.Key, clock *Clock, udp ...string) *Desk {
	return &Desk{
		clock: clock, hello: wire.Hello{Protocol: wire.Protocol, Main: main, UDP: udp},
		term: wire.Term{Number: wire.NextTerm(0, clock.Now())}, codes: map[wire.Key]*opened{}, changed: make(chan struct{}),
	}
}

func (d *Desk) NewCode(t testing.TB) wire.Code {
	t.Helper()
	c, err := wire.NewCode(rand.Reader, d.hello.Main)
	if err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := c.Key(d.hello.Main).Public()
	d.codes[k] = &opened{peer: wire.Peer{Key: k, Address: c.Address(d.hello.Main), Until: d.clock.Now().Add(wire.CodeLives)}}
	d.change()
	return c
}

func (d *Desk) change() {
	close(d.changed)
	d.changed = make(chan struct{})
}

func (d *Desk) Changed() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.changed
}

func (d *Desk) Hello(context.Context) (wire.Hello, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.codes {
		if c.by.IsZero() && d.clock.Now().Before(c.peer.Until) {
			return d.hello, nil
		}
	}
	return wire.Hello{}, wire.ErrClosed
}

func (d *Desk) Join(_ context.Context, by wire.Key, j wire.Join) (wire.Joined, error) {
	if err := j.Check(); err != nil {
		return wire.Joined{}, err
	}
	if j.Protocol != wire.Protocol {
		return wire.Joined{}, wire.ErrProtocol
	}
	if j.Key == by || j.Key == d.hello.Main {
		return wire.Joined{}, wire.ErrMessage
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.codes[by]
	switch {
	case c == nil || !d.clock.Now().Before(c.peer.Until), !c.by.IsZero() && c.by != j.Key:
		return wire.Joined{}, wire.ErrClosed
	case c.by == j.Key:
		return c.got, nil
	case j.Back != "":
		i := slices.IndexFunc(d.joined, func(p wire.Peer) bool { return p.Key == j.Key && p.Machine == j.Back })
		if i < 0 {
			return wire.Joined{}, wire.ErrClosed
		}
		c.by, c.got = j.Key, wire.Joined{Machine: j.Back, Name: "Helper", Address: d.joined[i].Address, Main: d.hello.Main, Term: d.term, UDP: d.hello.UDP, PhoneElsewhere: d.PhoneElsewhere.Load()}
		d.change()
		return c.got, nil
	case slices.ContainsFunc(d.joined, func(p wire.Peer) bool { return p.Key == j.Key }):
		return wire.Joined{}, wire.ErrClosed
	case len(d.joined) >= wire.MaxMachines-1:
		return wire.Joined{}, wire.ErrFull
	}
	p := wire.Peer{Key: j.Key, Address: d.free(), Machine: ids.New(wire.MachineID)}
	c.by = j.Key
	c.got = wire.Joined{Machine: p.Machine, Name: "Helper", Address: p.Address, Main: d.hello.Main, Term: d.term, UDP: d.hello.UDP}
	d.joined = append(d.joined, p)
	d.change()
	return c.got, nil
}

func (d *Desk) free() netip.Addr {
	a := wire.Main.Next()
	for slices.ContainsFunc(d.joined, func(p wire.Peer) bool { return p.Address == a }) {
		a = a.Next()
	}
	return a
}

// Remove takes a machine out for good.
func (d *Desk) Remove(machine string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.joined = slices.DeleteFunc(d.joined, func(p wire.Peer) bool { return p.Machine == machine })
	maps.DeleteFunc(d.codes, func(_ wire.Key, c *opened) bool { return machine != "" && c.got.Machine == machine })
	d.change()
}

func (d *Desk) Peers(context.Context) ([]wire.Peer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := slices.Clone(d.joined)
	for _, c := range d.codes {
		if d.clock.Now().Before(c.peer.Until) {
			out = append(out, c.peer)
		}
	}
	slices.SortFunc(out, func(a, b wire.Peer) int {
		return cmp.Or(a.Address.Compare(b.Address), cmp.Compare(a.Key.Hex(), b.Key.Hex()))
	})
	return out, nil
}
