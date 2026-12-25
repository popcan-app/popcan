package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"

	"github.com/popcan-app/popcan/internal/egress"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestThePhoneFindsItsWaysOutWhereItIs(t *testing.T) {
	t.Parallel()
	here, there := netip.MustParseAddr("172.30.0.2"), netip.MustParseAddr("172.31.255.254")
	around := wire.Networks{Guard: []netip.Prefix{netip.MustParsePrefix("172.31.0.0/16")}}
	lines := machinetest.NewLines()
	e := egressAt{lines: lines, here: fixedAddr(here), away: fixedAddr(there)}
	if a, err := e.EgressAddr(t.Context()); err != nil || a != here {
		t.Error("on this machine:", a, err)
	}
	lines.SetSite(machines.Site{Machine: "m_b", Networks: around}, true)
	if a, err := e.EgressAddr(t.Context()); err != nil || a != there {
		t.Error("on another one:", a, err)
	}
	lines.SetSite(machines.Site{Machine: "m_b"}, false)
	if a, err := e.EgressAddr(t.Context()); err != nil || a != there {
		t.Error("before its networks are known:", a, err)
	}
	lines.SetSite(machines.Site{Machine: "m_b", Networks: around, Away: true}, true)
	if a, err := e.EgressAddr(t.Context()); !errors.Is(err, wire.ErrAway) {
		t.Error("while it is away:", a, err)
	}
}

type queue chan net.Conn

func (q queue) Accept() (net.Conn, error) {
	c, ok := <-q
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (queue) Close() error   { return nil }
func (queue) Addr() net.Addr { return &net.TCPAddr{} }

type oneListener struct {
	machines.Lines
	l net.Listener
}

func (o oneListener) Egress(context.Context) (net.Listener, error) { return o.l, nil }

func TestTheWaysOutAnswerInTheTunnel(t *testing.T) {
	t.Parallel()
	srv := egress.New(egress.Options{})
	t.Cleanup(func() { _ = srv.Close() })
	q := make(queue)
	t.Cleanup(func() { close(q) })
	go serveMachines(t.Context(), oneListener{l: q}, srv)
	ours, theirs := net.Pipe()
	t.Cleanup(func() { _ = ours.Close() })
	q <- theirs
	go func() { _, _ = io.WriteString(ours, "GET / HTTP/1.1\r\nHost: x\r\n\r\n") }()
	b := make([]byte, 5)
	if _, err := io.ReadFull(ours, b); err != nil || string(b) != "HTTP/" {
		t.Errorf("%q %v", b, err)
	}
}
