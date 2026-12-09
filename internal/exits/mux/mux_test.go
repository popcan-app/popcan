package mux

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/exits/fake"
	"github.com/popcan-app/popcan/internal/routing"
)

const target = "192.0.2.10:7"

type picky struct {
	*fake.Pool
	refuse string
}

func (p picky) Validate(specs []exits.Spec) error {
	for _, s := range specs {
		if s.ID == p.refuse {
			return exits.ErrSpec
		}
	}
	return nil
}

func fakes(t *testing.T) (*fake.Pool, *fake.Pool) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	exitstest.EchoServer(t, ln)
	dial := func(ctx context.Context, _, network, addr string) (net.Conn, error) {
		if addr != target {
			return nil, net.UnknownNetworkError("unreachable")
		}
		return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
	}
	wg, ov := fake.New(), fake.New()
	wg.SetDialer(dial)
	ov.SetDialer(dial)
	return wg, ov
}

func TestConformance(t *testing.T) {
	exitstest.Run(t, func(t *testing.T) exitstest.Harness {
		wg, ov := fakes(t)
		p := New(map[string]exits.Pool{exits.KindWireGuard: wg, exits.KindOpenVPN: ov})
		n := 0
		spec := func(_ *testing.T, id string) exits.Spec {
			n++
			if n%2 == 0 {
				return exits.Spec{ID: id, Kind: exits.KindOpenVPN}
			}
			return exits.Spec{ID: id, Kind: exits.KindWireGuard, WireGuard: routing.WireGuard{PrivateKey: "key-" + id + string(rune('a'+n))}}
		}
		return exitstest.Harness{
			Pool: p,
			Spec: spec,
			DeadSpec: func(t *testing.T, id string) exits.Spec {
				wg.SetDown(id, true)
				ov.SetDown(id, true)
				return spec(t, id)
			},
			Target: target,
		}
	})
}

func TestRoutesByKind(t *testing.T) {
	wg, ov := fakes(t)
	p := New(map[string]exits.Pool{exits.KindWireGuard: wg, exits.KindOpenVPN: picky{Pool: ov, refuse: "bad"}})
	t.Cleanup(func() { _ = p.Close() })
	set := []exits.Spec{{ID: "w", Kind: exits.KindWireGuard}, {ID: "o", Kind: exits.KindOpenVPN}}
	if err := p.Apply(t.Context(), set); err != nil {
		t.Fatal(err)
	}
	if got := wg.Applied(); len(got) != 1 || got[0].ID != "w" {
		t.Fatalf("wireguard got %+v", got)
	}
	if got := ov.Applied(); len(got) != 1 || got[0].ID != "o" {
		t.Fatalf("openvpn got %+v", got)
	}
	if hs := p.Health(); len(hs) != 2 || hs[0].ID != "o" || hs[1].ID != "w" {
		t.Fatalf("health %+v", hs)
	}
	for name, bad := range map[string][]exits.Spec{
		"unknown kind":      {{ID: "w", Kind: exits.KindWireGuard}, {ID: "x", Kind: "ipsec"}},
		"same id twice":     {{ID: "w", Kind: exits.KindWireGuard}, {ID: "w", Kind: exits.KindOpenVPN}},
		"refused by a kind": {{ID: "w", Kind: exits.KindWireGuard}, {ID: "bad", Kind: exits.KindOpenVPN}},
	} {
		if err := p.Apply(t.Context(), bad); !errors.Is(err, exits.ErrSpec) {
			t.Fatalf("%s: %v", name, err)
		}
		if err := p.Validate(bad); !errors.Is(err, exits.ErrSpec) {
			t.Fatalf("validate %s: %v", name, err)
		}
	}
	if err := p.Validate(set); err != nil {
		t.Fatal(err)
	}
	if wg.Applies() != 1 || ov.Applies() != 1 {
		t.Fatal("a refused set reached a pool")
	}
	if err := p.Apply(t.Context(), set[:1]); err != nil {
		t.Fatal(err)
	}
	if len(ov.Applied()) != 0 {
		t.Fatal("removed kind kept its exit")
	}
	if _, err := p.Dial(t.Context(), "o", "tcp", target); !errors.Is(err, exits.ErrUnknown) {
		t.Fatalf("dial removed: %v", err)
	}
}

func TestSubPoolFailureKeepsItsExits(t *testing.T) {
	wg, ov := fakes(t)
	p := New(map[string]exits.Pool{exits.KindWireGuard: wg, exits.KindOpenVPN: ov})
	if err := p.Apply(t.Context(), []exits.Spec{{ID: "w", Kind: exits.KindWireGuard}, {ID: "o", Kind: exits.KindOpenVPN}}); err != nil {
		t.Fatal(err)
	}
	_ = ov.Close()
	if err := p.Apply(t.Context(), []exits.Spec{{ID: "w2", Kind: exits.KindWireGuard}}); !errors.Is(err, exits.ErrClosed) {
		t.Fatalf("apply: %v", err)
	}
	if _, err := p.Dial(t.Context(), "o", "tcp", target); !errors.Is(err, exits.ErrClosed) {
		t.Fatalf("dial through the failed pool: %v", err)
	}
	c, err := p.Dial(t.Context(), "w2", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	_ = p.Close()
	if _, err := p.Dial(t.Context(), "w2", "tcp", target); !errors.Is(err, exits.ErrClosed) {
		t.Fatalf("dial after close: %v", err)
	}
}
