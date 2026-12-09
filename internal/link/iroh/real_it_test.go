//go:build it

package iroh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/contracts/relay"
)

type ticketPortal struct {
	url    string
	ticket func() relay.TicketResponse
}

func (p ticketPortal) RelayOn(context.Context) bool    { return true }
func (p ticketPortal) Relays(context.Context) []string { return []string{p.url} }
func (p ticketPortal) RelayTicket(context.Context, ed25519.PrivateKey) (relay.TicketResponse, error) {
	return p.ticket(), nil
}

func startRelay(t *testing.T, bin string, tokens ...string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	conf := filepath.Join(t.TempDir(), "relay.toml")
	list := ""
	for _, tk := range tokens {
		list += fmt.Sprintf("%q,", tk)
	}
	body := fmt.Sprintf("enable_relay = true\nhttp_bind_addr = %q\nenable_quic_addr_discovery = false\nenable_metrics = false\naccess.shared_token = [%s]\n", addr, list)
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out safeBuffer
	cmd := exec.Command(bin, "--config-path", conf)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(out.String())
		}
	})
	url := "http://" + addr
	eventually(t, "relay start", func() bool {
		res, err := http.Get(url + "/ping")
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	return url
}

func realLink(t *testing.T, bin, url string, seed byte, ticket func() relay.TicketResponse) *Link {
	t.Helper()
	dir, err := os.MkdirTemp("", "pl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := New(Options{Dir: dir, Binary: bin, Bind: "127.0.0.1:0", Key: testKey(seed), Portal: ticketPortal{url, ticket}, Poll: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	r := rig{l: l}
	r.run(t)
	r.waitUp(t)
	return l
}

func connected(l *Link) func() bool {
	return func() bool { st, _ := l.Status(); return st.Relay != "" }
}

func TestRealHelpers(t *testing.T) {
	relayBin, linkBin := os.Getenv("IROH_RELAY_BIN"), os.Getenv("POPCAN_LINK_BIN")
	if relayBin == "" || linkBin == "" {
		t.Skip("run make link-it: it builds popcan-link and iroh-relay")
	}
	now := time.Now().UTC().Truncate(time.Second)
	main, joiner, stranger := issue(peerID(1), now), issue(peerID(2), now), issue(peerID(4), now)
	url := startRelay(t, relayBin, main.Ticket, joiner.Ticket)
	fixed := func(r relay.TicketResponse) func() relay.TicketResponse {
		return func() relay.TicketResponse { return r }
	}
	a := realLink(t, linkBin, url, 1, fixed(main))
	b := realLink(t, linkBin, url, 2, fixed(joiner))
	eventually(t, "relay connection", connected(a))
	eventually(t, "relay connection", connected(b))
	ln, err := a.Listen(ALPNJoin)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	t.Run("bytes over the relay", func(t *testing.T) {
		out, err := b.Dial(t.Context(), a.ID(), ALPNJoin, Route{Relay: url})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		sent := bytes.Repeat([]byte("popcan"), 50_000)
		go func() { _, _ = out.Write(sent); _ = out.CloseWrite() }()
		in, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if in.(*Conn).RemoteID() != b.ID() {
			t.Fatal("wrong remote")
		}
		got, err := io.ReadAll(in)
		if err != nil || !bytes.Equal(got, sent) {
			t.Fatalf("%d bytes, %v", len(got), err)
		}
		if _, err := in.Write([]byte("ok")); err != nil {
			t.Fatal(err)
		}
		_ = in.Close()
		if back, err := io.ReadAll(out); err != nil || string(back) != "ok" {
			t.Fatalf("%q %v", back, err)
		}
	})
	t.Run("closed ALPN", func(t *testing.T) {
		if _, err := b.Dial(t.Context(), a.ID(), ALPNMesh, Route{Relay: url}); !errors.Is(err, ErrUnreachable) {
			t.Fatal(err)
		}
	})
	t.Run("a refused ticket never reaches the relay", func(t *testing.T) {
		c := realLink(t, linkBin, url, 4, fixed(stranger))
		if _, err := c.Dial(t.Context(), a.ID(), ALPNJoin, Route{Relay: url}); !errors.Is(err, ErrUnreachable) {
			t.Fatal(err)
		}
		if connected(c)() {
			t.Fatal("connected with a refused ticket")
		}
	})
	t.Run("a renewed ticket is used without a restart", func(t *testing.T) {
		c := realLink(t, linkBin, url, 4, fixed(stranger))
		if err := writeFile(c.opt.Dir, "ticket", joiner.Ticket+"\n"); err != nil {
			t.Fatal(err)
		}
		eventually(t, "connection with the new ticket", connected(c))
	})
}
