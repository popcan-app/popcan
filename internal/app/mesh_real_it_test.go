//go:build it

package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/peers"
)

func TestRealHelpersJoinAndUseDevices(t *testing.T) {
	relayBin, linkBin := os.Getenv("IROH_RELAY_BIN"), os.Getenv("POPCAN_LINK_BIN")
	if relayBin == "" || linkBin == "" {
		t.Skip("run make link-it: it builds popcan-link and iroh-relay")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	var up atomic.Bool
	start := func(name string, seed byte) *server {
		return startServer(t, serverConfig{name: name, url: "http://" + addr, helper: linkBin, seed: seed, relay: true, probe: func(context.Context, string) bool { return up.Load() }})
	}
	main, node := start("Home", 1), start("Office", 2)
	var tokens []string
	for _, s := range []*server{main, node} {
		tk, err := s.portal.RelayTicket(t.Context(), s.a.Peers.EndpointKey())
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, tk.Ticket)
	}
	conf := filepath.Join(t.TempDir(), "relay.toml")
	body := fmt.Sprintf("enable_relay = true\nhttp_bind_addr = %q\nenable_quic_addr_discovery = false\nenable_metrics = false\naccess.shared_token = [%q, %q]\n", addr, tokens[0], tokens[1])
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(relayBin, "--config-path", conf)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	until(t, "relay start", func() bool {
		res, err := http.Get("http://" + addr + "/ping")
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	up.Store(true)
	main.relayOn()
	node.relayOn()
	pair(t, main, node)
	if l := roster(t, main); len(l) != 1 || l[0].Role != peers.RoleMember || l[0].Address != "" {
		t.Fatalf("roster %+v", l)
	}
	useDevices(t, main, node)
}
