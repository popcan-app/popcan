package machine_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/exits/machine"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
)

const target = "203.0.113.10:7"

func lines(t *testing.T) *machinetest.Lines {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	exitstest.EchoServer(t, ln)
	l := machinetest.NewLines()
	l.Public = func(ctx context.Context, _ string, _ netip.AddrPort) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
	}
	return l
}

func TestConformance(t *testing.T) {
	exitstest.Run(t, func(t *testing.T) exitstest.Harness {
		l := lines(t)
		known := []machines.Exit{}
		spec := func(id string, away bool) exits.Spec {
			known = append(known, machines.Exit{Machine: "m_" + id, Name: id, Away: away})
			l.SetExits(known...)
			return exits.Spec{ID: id, Kind: exits.KindMachine, Machine: "m_" + id}
		}
		return exitstest.Harness{
			Pool:     machine.New(l),
			Spec:     func(_ *testing.T, id string) exits.Spec { return spec(id, false) },
			DeadSpec: func(_ *testing.T, id string) exits.Spec { return spec(id, true) },
			Target:   target,
		}
	})
}

func TestAnExitThatIsTurnedOffEndsItsConnections(t *testing.T) {
	l := lines(t)
	p := machine.New(l)
	t.Cleanup(func() { _ = p.Close() })
	l.SetExits(machines.Exit{Machine: "m_a"})
	s := exits.Spec{ID: "m-a", Kind: exits.KindMachine, Machine: "m_a"}
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	c, err := p.Dial(t.Context(), "m-a", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	exitstest.Echo(t, c)
	l.SetExits()
	if _, err := p.Dial(t.Context(), "m-a", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatalf("before the plan follows: %v", err)
	}
	if err := p.Apply(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("the connection goes on")
	}
}
