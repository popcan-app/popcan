package exitstest

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
)

type Harness struct {
	Pool     exits.Pool
	Spec     func(t *testing.T, id string) exits.Spec
	DeadSpec func(t *testing.T, id string) exits.Spec
	Target   string
	Wait     time.Duration
}

func Run(t *testing.T, factory func(t *testing.T) Harness) {
	t.Helper()
	setup := func(t *testing.T) Harness {
		h := factory(t)
		if h.Wait == 0 {
			h.Wait = 15 * time.Second
		}
		t.Cleanup(func() { _ = h.Pool.Close() })
		return h
	}

	t.Run("unknown exit", func(t *testing.T) {
		h := setup(t)
		if _, err := h.Pool.Dial(t.Context(), "nope", "tcp", h.Target); !errors.Is(err, exits.ErrUnknown) {
			t.Fatalf("dial: %v", err)
		}
		if _, err := h.Pool.Probe(t.Context(), "nope"); !errors.Is(err, exits.ErrUnknown) {
			t.Fatalf("probe: %v", err)
		}
		if len(h.Pool.Health()) != 0 {
			t.Fatal("health of an empty pool")
		}
	})

	t.Run("dial through an up exit", func(t *testing.T) {
		h := setup(t)
		apply(t, h.Pool, h.Spec(t, "up"))
		WaitUp(t, h.Pool, "up", h.Wait)
		c := dial(t, h.Pool, "up", h.Target)
		Echo(t, c)
		_ = c.Close()
		d, err := h.Pool.Probe(t.Context(), "up")
		if err != nil || d <= 0 {
			t.Fatalf("probe %v %v", d, err)
		}
		hs := h.Pool.Health()
		if len(hs) != 1 || hs[0].ID != "up" || hs[0].State != exits.Up || hs[0].Latency <= 0 || hs[0].RX == 0 || hs[0].TX == 0 {
			t.Fatalf("health %+v", hs)
		}
	})

	t.Run("down exit refuses and never falls back", func(t *testing.T) {
		h := setup(t)
		apply(t, h.Pool, h.DeadSpec(t, "dead"))
		if _, err := h.Pool.Dial(t.Context(), "dead", "tcp", h.Target); !errors.Is(err, exits.ErrDown) {
			t.Fatalf("dial: %v", err)
		}
		if _, err := h.Pool.Probe(t.Context(), "dead"); !errors.Is(err, exits.ErrDown) {
			t.Fatalf("probe: %v", err)
		}
		if hs := h.Pool.Health(); len(hs) != 1 || hs[0].State == exits.Up {
			t.Fatalf("health %+v", hs)
		}
	})

	t.Run("only tcp to IP literals", func(t *testing.T) {
		h := setup(t)
		apply(t, h.Pool, h.Spec(t, "up"))
		WaitUp(t, h.Pool, "up", h.Wait)
		for _, c := range [][2]string{{"udp", h.Target}, {"tcp", "name.example.com:80"}, {"tcp", ""}, {"unix", "/tmp/x"}} {
			if conn, err := h.Pool.Dial(t.Context(), "up", c[0], c[1]); err == nil {
				_ = conn.Close()
				t.Fatalf("%s %s dialed", c[0], c[1])
			}
		}
	})

	t.Run("apply is idempotent", func(t *testing.T) {
		h := setup(t)
		s := h.Spec(t, "up")
		apply(t, h.Pool, s)
		WaitUp(t, h.Pool, "up", h.Wait)
		c := dial(t, h.Pool, "up", h.Target)
		defer func() { _ = c.Close() }()
		apply(t, h.Pool, s)
		apply(t, h.Pool, s)
		Echo(t, c)
		if hs := h.Pool.Health(); len(hs) != 1 || hs[0].State != exits.Up {
			t.Fatalf("health %+v", hs)
		}
	})

	t.Run("removed exits are unknown", func(t *testing.T) {
		h := setup(t)
		apply(t, h.Pool, h.Spec(t, "a"), h.DeadSpec(t, "b"))
		if hs := h.Pool.Health(); len(hs) != 2 || hs[0].ID != "a" || hs[1].ID != "b" {
			t.Fatalf("health not in id order %+v", hs)
		}
		apply(t, h.Pool)
		for _, id := range []string{"a", "b"} {
			if _, err := h.Pool.Dial(t.Context(), id, "tcp", h.Target); !errors.Is(err, exits.ErrUnknown) {
				t.Fatalf("%s: %v", id, err)
			}
		}
		if len(h.Pool.Health()) != 0 {
			t.Fatal("removed exit in health")
		}
	})

	t.Run("hostile specs leave the set unchanged", func(t *testing.T) {
		h := setup(t)
		good := h.Spec(t, "up")
		apply(t, h.Pool, good)
		WaitUp(t, h.Pool, "up", h.Wait)
		other := h.Spec(t, "other")
		sameKey := other
		sameKey.WireGuard.PrivateKey = good.WireGuard.PrivateKey
		reserved := other
		reserved.ID = "direct"
		blocked := other
		blocked.ID = "block"
		badID := other
		badID.ID = "Bad ID\n"
		kind := other
		kind.Kind = "ipsec"
		slow := other
		slow.Reconnect = time.Hour
		many := make([]exits.Spec, exits.MaxExits+1)
		for i := range many {
			many[i] = other
		}
		hostile := map[string][]exits.Spec{
			"duplicate id": {good, good},
			"direct":       {good, reserved},
			"block":        {good, blocked},
			"bad id":       {good, badID},
			"kind":         {good, kind},
			"reconnect":    {good, slow},
			"too many":     many,
		}
		if good.WireGuard.PrivateKey != "" {
			hostile["same key twice"] = []exits.Spec{good, sameKey}
		}
		for name, set := range hostile {
			if err := h.Pool.Apply(t.Context(), set); !errors.Is(err, exits.ErrSpec) {
				t.Fatalf("%s accepted: %v", name, err)
			}
		}
		if hs := h.Pool.Health(); len(hs) != 1 || hs[0].ID != "up" {
			t.Fatalf("set changed %+v", hs)
		}
		c := dial(t, h.Pool, "up", h.Target)
		Echo(t, c)
		_ = c.Close()
	})

	t.Run("concurrent dial and apply", func(t *testing.T) {
		h := setup(t)
		a, b := h.Spec(t, "a"), h.DeadSpec(t, "b")
		apply(t, h.Pool, a)
		WaitUp(t, h.Pool, "a", h.Wait)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		errs := make(chan error, 64)
		for i := range 8 {
			wg.Go(func() {
				for j := range 10 {
					if i%2 == 0 {
						set := []exits.Spec{a}
						if j%2 == 0 {
							set = append(set, b)
						}
						if err := h.Pool.Apply(ctx, set); err != nil {
							errs <- err
						}
						continue
					}
					_ = h.Pool.Health()
					c, err := h.Pool.Dial(ctx, []string{"a", "b"}[j%2], "tcp", h.Target)
					if err == nil {
						_ = c.Close()
					} else if !errors.Is(err, exits.ErrDown) && !errors.Is(err, exits.ErrUnknown) && ctx.Err() == nil {
						errs <- err
					}
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	})

	t.Run("close", func(t *testing.T) {
		h := setup(t)
		apply(t, h.Pool, h.DeadSpec(t, "a"))
		if err := h.Pool.Close(); err != nil {
			t.Fatal(err)
		}
		if err := h.Pool.Apply(t.Context(), nil); !errors.Is(err, exits.ErrClosed) {
			t.Fatalf("apply after close: %v", err)
		}
		if _, err := h.Pool.Dial(t.Context(), "a", "tcp", h.Target); !errors.Is(err, exits.ErrClosed) {
			t.Fatalf("dial after close: %v", err)
		}
	})
}

func apply(t *testing.T, p exits.Pool, specs ...exits.Spec) {
	t.Helper()
	if err := p.Apply(t.Context(), specs); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

func dial(t *testing.T, p exits.Pool, exit, target string) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c, err := p.Dial(ctx, exit, "tcp", target)
	if err != nil {
		t.Fatalf("dial %s: %v", exit, err)
	}
	return c
}

func WaitUp(t *testing.T, p exits.Pool, exit string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		for _, h := range p.Health() {
			if h.ID == exit && h.State == exits.Up {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s not up within %s: %+v", exit, within, p.Health())
		}
		<-tick.C
	}
}

func Echo(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("echo %q %v", b, err)
	}
}

func EchoServer(t *testing.T, ln net.Listener) {
	t.Helper()
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
}
