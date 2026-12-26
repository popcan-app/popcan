package openvpn

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
)

type clock struct {
	mu  sync.Mutex
	off time.Duration
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.off)
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.off += d
	c.mu.Unlock()
}

func TestASilentServerIsNoticedWhileAppsUseIt(t *testing.T) {
	c := &clock{}
	p := newPool(t, Options{Now: c.now})
	if err := p.Apply(t.Context(), []exits.Spec{spec(t, "a", "silent.example")}); err != nil {
		t.Fatal(err)
	}
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Up && h.Latency > 0 })
	p.mu.Lock()
	tun := p.tunnels["a"]
	p.mu.Unlock()
	tun.mu.Lock()
	server := tun.run.pid
	tun.mu.Unlock()
	if err := syscall.Kill(server, syscall.SIGUSR1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	c.advance(time.Minute)
	time.Sleep(200 * time.Millisecond)
	tun.mu.Lock()
	idle := tun.silent || tun.probing || !tun.asked.IsZero()
	tun.mu.Unlock()
	if idle {
		t.Fatal("an idle exit is asked for more than its first answer")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := p.Dial(ctx, "a", "tcp", target); err == nil || errors.Is(err, exits.ErrDown) {
		t.Fatalf("the server is silent, and nobody knows yet: %v", err)
	}
	c.advance(silentAfter)
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Down && h.Error == "connect" })
	if err := syscall.Kill(server, syscall.SIGUSR2); err != nil {
		t.Fatal(err)
	}
	waitHealth(t, p, "a", func(h exits.Health) bool { return h.State == exits.Up })
}
