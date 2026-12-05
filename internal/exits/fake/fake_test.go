package fake

import (
	"context"
	"net"
	"testing"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/routing"
)

const target = "192.0.2.10:7"

func TestConformance(t *testing.T) {
	exitstest.Run(t, func(t *testing.T) exitstest.Harness {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		exitstest.EchoServer(t, ln)
		p := New()
		p.SetDialer(func(ctx context.Context, _, network, addr string) (net.Conn, error) {
			if addr != target {
				return nil, net.UnknownNetworkError("unreachable")
			}
			return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
		})
		n := 0
		spec := func(t *testing.T, id string) exits.Spec {
			n++
			return exits.Spec{ID: id, Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{PrivateKey: "key-" + id + string(rune('a'+n))}}
		}
		return exitstest.Harness{
			Pool: p,
			Spec: spec,
			DeadSpec: func(t *testing.T, id string) exits.Spec {
				p.SetDown(id, true)
				return spec(t, id)
			},
			Target: target,
		}
	})
}

func TestAppliedAndCounters(t *testing.T) {
	p := New()
	s := exits.Spec{ID: "a", Kind: exits.KindWireGuard}
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	if got := p.Applied(); len(got) != 1 || got[0].ID != "a" || p.Applies() != 1 {
		t.Fatal(got)
	}
	p.SetLatency("a", 0)
	if d, err := p.Probe(t.Context(), "a"); err != nil || d <= 0 {
		t.Fatal(d, err)
	}
}
