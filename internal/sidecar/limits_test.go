package sidecar

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestMemoryLimitFollowsTheContainer(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	for body, want := range map[string]int64{
		"268435456\n": 192 << 20, "134217728": 96 << 20, "max\n": 192 << 20, "9223372036854771712": 192 << 20, "x": 192 << 20, "0": 192 << 20,
	} {
		p := filepath.Join(dir, "memory.max")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := memoryLimit(missing, p); got != want {
			t.Fatalf("%q: %d, want %d", body, got, want)
		}
	}
	if got := memoryLimit(missing); got != 192<<20 {
		t.Fatal(got)
	}
}

func TestEventQueueIsBoundedInBytes(t *testing.T) {
	s := &Server{Token: strings.Repeat("t", MinTokenLen)}
	s.init()
	body := make([]byte, traffic.BodyCap)
	for range 200 {
		s.Emit(traffic.Event{Flow: &traffic.Flow{Host: "a.example", ReqBody: body, RespBody: body}})
	}
	var held, stripped int64
	for range 200 {
		e := <-s.events.ch
		held += eventBytes(e)
		if e.Flow.Host != "a.example" {
			t.Fatal("flow lost")
		}
		if e.Flow.RespBody == nil {
			if !e.Flow.Truncated {
				t.Fatal("stripped flow not marked")
			}
			stripped++
		}
	}
	if held > EventBytes || stripped == 0 || held != s.events.bytes.Load() {
		t.Fatalf("held %d counted %d stripped %d", held, s.events.bytes.Load(), stripped)
	}
}

func TestRunBindsTheDataPlaneAtStart(t *testing.T) {
	cfg, err := ParseFlags(nil, os.Stderr)
	if err != nil || cfg.Net != (netplan.Listeners{TCP: netplan.PortTCP, DNS: netplan.PortDNS, RouteDNS: netplan.PortRouteDNS, Mitm: netplan.PortMitm}) {
		t.Fatal(cfg, err)
	}
	var ports [4]int
	for i := range ports {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		ports[i] = ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
	}
	cfg.Net = netplan.Listeners{TCP: ports[0], DNS: ports[1], RouteDNS: ports[2], Mitm: ports[3]}
	cfg.Listen, cfg.TokenFile = "127.0.0.1:0", filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(cfg.TokenFile, []byte(strings.Repeat("t", MinTokenLen)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, nil, slog.New(slog.DiscardHandler)) }()
	for _, port := range ports {
		var c net.Conn
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if c, err = net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatalf("port %d not bound without a config: %v", port, err)
		}
		_ = c.Close()
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
