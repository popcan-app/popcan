package wireguard

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
)

func TestASilentPeerIsNoticedWhileAppsUseIt(t *testing.T) {
	c := &clock{}
	p := New(Options{Now: c.now, Tick: time.Hour})
	defer func() { _ = p.Close() }()
	client, server := newKey(t), newKey(t)
	far := startPeer(t, server, client.pub)
	s := liveSpec(t, "a")
	s.WireGuard.PrivateKey, s.WireGuard.PeerKey = b64(client.priv), b64(server.pub)
	s.WireGuard.Endpoint = "127.0.0.1:" + strconv.Itoa(far.port)
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	if err := far.dev.Down(); err != nil {
		t.Fatal(err)
	}
	p.tick()
	c.advance(time.Minute)
	p.tick()
	if h := state(p, "a"); h.State != exits.Up {
		t.Fatalf("an idle exit is asked nothing, yet %+v", h)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := p.Dial(ctx, "a", "tcp", target); err == nil || errors.Is(err, exits.ErrDown) {
		t.Fatalf("the peer is silent, and nobody knows yet: %v", err)
	}
	p.tick()
	c.advance(SilentAfter - time.Second)
	p.tick()
	if h := state(p, "a"); h.State != exits.Up {
		t.Fatalf("too early: %+v", h)
	}
	c.advance(time.Second)
	if h := state(p, "a"); h.State != exits.Down || h.Error != "handshake" {
		t.Fatalf("a silent peer is not noticed: %+v", h)
	}
	if _, err := p.Dial(t.Context(), "a", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatal(err)
	}
	if err := far.dev.Up(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(15 * time.Second); state(p, "a").State != exits.Up; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the peer is back: %+v", state(p, "a"))
		}
		p.tick()
	}
	conn, err := p.Dial(t.Context(), "a", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	exitstest.Echo(t, conn)
	_ = conn.Close()
}
