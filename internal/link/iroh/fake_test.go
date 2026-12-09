package iroh

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/popcan-app/contracts/relay"
)

const (
	peerEcho byte = iota + 20
	peerImpostor
	peerFlood
	peerBusy
	peerCrash
	peerSilent
	peerAccept
	peerOtherALPN
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--key" {
		os.Exit(fakeHelper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func peerID(seed byte) relay.EndpointID {
	return relay.EndpointID(testKey(seed).Public().(ed25519.PublicKey))
}

func testKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

type fake struct {
	id      string
	relay   string
	mu      sync.Mutex
	allowed []string
	waiting map[string]chan net.Conn
}

func fakeHelper(args []string) int {
	flags := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		flags[args[i]] = args[i+1]
	}
	info, err := os.Stat(flags["--key"])
	if err != nil || info.Mode().Perm() != 0o600 || len(os.Environ()) != 0 {
		return 2
	}
	raw, _ := os.ReadFile(flags["--key"])
	seed, err := hex.DecodeString(strings.TrimSuffix(string(raw), "\n"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return 2
	}
	ticket, err := os.Stat(flags["--relay-token"])
	if err != nil || ticket.Mode().Perm() != 0o600 {
		return 2
	}
	if strings.Contains(flags["--relay"], "crash") {
		return 1
	}
	_ = os.Remove(flags["--socket"])
	ln, err := net.Listen("unix", flags["--socket"])
	if err != nil {
		return 1
	}
	f := &fake{
		id: hex.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)), relay: flags["--relay"],
		waiting: map[string]chan net.Conn{ALPNJoin: make(chan net.Conn), ALPNMesh: make(chan net.Conn)},
	}
	if strings.Contains(f.relay, "impostor") {
		f.id = peerID(peerImpostor).String()
	}
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	fmt.Fprintln(os.Stderr, "fake: ready")
	<-term
	_ = ln.Close()
	return 0
}

func head(alpn, remote string) string {
	return fmt.Sprintf(`{"alpn":%q,"remote":%q,"v":3}`+"\n", alpn, remote)
}

func (f *fake) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	line, err := r.ReadString('\n')
	if err != nil {
		return
	}
	w := strings.Fields(line)
	switch w[0] {
	case "STATUS":
		rel := fmt.Sprintf("%q", f.relay)
		if strings.Contains(f.relay, "refused") {
			rel = "null"
		}
		fmt.Fprintf(c, `{"addrs":["127.0.0.1:7000"],"id":%q,"relay":%s,"v":3}`+"\n", f.id, rel)
	case "ALLOW":
		f.mu.Lock()
		f.allowed = w[1:]
		f.mu.Unlock()
		list := make([]string, 0, 2)
		for _, a := range w[1:] {
			list = append(list, fmt.Sprintf("%q", a))
		}
		fmt.Fprintf(c, `{"alpns":[%s],"v":3}`+"\n", strings.Join(list, ","))
	case "ACCEPT":
		f.mu.Lock()
		ok := slices.ContainsFunc(f.allowed, func(a string) bool { return a == w[1] || strings.HasPrefix(a, w[1]+"=") })
		f.mu.Unlock()
		if !ok {
			fmt.Fprintln(c, `{"error":"alpn"}`)
			return
		}
		gone := make(chan struct{})
		go func() { _, _ = r.Peek(1); close(gone) }()
		select {
		case peer := <-f.waiting[w[1]]:
			defer peer.Close()
			fmt.Fprint(c, head(w[1], peerID(peerAccept).String()))
			go func() { _, _ = io.Copy(c, peer); _ = c.(*net.UnixConn).CloseWrite() }()
			<-gone
			_, _ = io.Copy(peer, r)
		case <-gone:
		}
	case "DIAL":
		f.dial(c, r, w[1], w[2])
	}
}

func (f *fake) dial(c net.Conn, r io.Reader, id, alpn string) {
	switch id {
	case peerID(peerEcho).String():
		fmt.Fprint(c, head(alpn, id))
		_, _ = io.Copy(c, r)
	case peerID(peerImpostor).String():
		fmt.Fprint(c, head(alpn, peerID(peerEcho).String()))
	case peerID(peerOtherALPN).String():
		fmt.Fprint(c, head(ALPNMesh, id))
	case peerID(peerFlood).String():
		_, _ = c.Write(bytes.Repeat([]byte("a"), 1<<20))
	case peerID(peerBusy).String():
		fmt.Fprintln(c, `{"error":"busy"}`)
	case peerID(peerSilent).String():
		_, _ = io.Copy(io.Discard, r)
	case peerID(peerAccept).String():
		fmt.Fprint(c, head(alpn, id))
		mine, theirs := net.Pipe()
		f.waiting[alpn] <- theirs
		go func() { _, _ = io.Copy(c, mine) }()
		_, _ = io.Copy(mine, r)
		_ = mine.Close()
	case peerID(peerCrash).String():
		os.Exit(1)
	default:
		fmt.Fprintln(c, `{"error":"dial"}`)
	}
}
