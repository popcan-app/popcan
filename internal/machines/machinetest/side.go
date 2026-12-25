package machinetest

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/device"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/wgnet"
)

// flood is a little more than the time in which WireGuard ignores a second handshake of one key. A machine that starts
// again sooner would wait 5 seconds for the next try.
const flood = 60 * time.Millisecond

// Side is one machine's end of the tunnel.
type Side struct {
	// At is its address on the Net, Address the one in the tunnel.
	At      netip.AddrPort
	Address netip.Addr
	Key     wire.PrivateKey

	t   testing.TB
	net *Net

	mu    sync.Mutex
	dev   *device.Device
	tun   *wgnet.Tun
	peers map[wire.Key]string
}

var _ wire.Net = (*Side)(nil)

func NewKey(t testing.TB) wire.PrivateKey {
	t.Helper()
	k, err := wire.NewPrivateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Up starts a machine at an address. It knows nobody yet.
func (n *Net) Up(t testing.TB, key wire.PrivateKey, address netip.Addr, at netip.AddrPort) *Side {
	t.Helper()
	s := &Side{At: at, Address: address, Key: key, t: t, net: n, peers: map[wire.Key]string{}}
	s.start()
	t.Cleanup(s.Down)
	return s
}

func (s *Side) start() {
	s.t.Helper()
	tun, err := wgnet.New([]netip.Addr{s.Address}, wire.MTU)
	if err != nil {
		s.t.Fatal(err)
	}
	dev := device.NewDevice(tun, s.net.Bind(s.At), device.NewLogger(device.LogLevelSilent, ""))
	text := "private_key=" + s.Key.OpenHex() + "\n" + strings.Join(slices.Collect(maps.Values(s.peers)), "")
	if err := dev.IpcSet(text); err != nil {
		s.t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		s.t.Fatal(err)
	}
	s.dev, s.tun = dev, tun
}

// Down ends the machine without a word to the others. Its connections and listeners end too.
func (s *Side) Down() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dev != nil {
		s.dev.Close()
		s.dev = nil
		time.Sleep(flood)
	}
}

// Restart begins again with the same key, address and peers. Listeners have to be made again.
func (s *Side) Restart() {
	s.t.Helper()
	s.Down()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.start()
}

// Allow lets in exactly these peers, as the main machine does. Those that stay keep their connections.
func (s *Side) Allow(peers []wire.Peer) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	next, text := map[wire.Key]string{}, strings.Builder{}
	for _, p := range peers {
		next[p.Key] = fmt.Sprintf("public_key=%s\nreplace_allowed_ips=true\nallowed_ip=%s/32\n", p.Key.Hex(), p.Address)
		if s.peers[p.Key] != next[p.Key] {
			text.WriteString(next[p.Key])
		}
	}
	for k := range s.peers {
		if _, ok := next[k]; !ok {
			text.WriteString("public_key=" + k.Hex() + "\nremove=true\n")
		}
	}
	s.set(text.String())
	s.peers = next
}

// Connect goes to the main machine, as a helper does. It says hello at once and then every second.
func (s *Side) Connect(main wire.Key, at netip.AddrPort) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	text := fmt.Sprintf("public_key=%s\nendpoint=%s\npersistent_keepalive_interval=1\nreplace_allowed_ips=true\nallowed_ip=%s/32\n", main.Hex(), at, wire.Main)
	s.set(text)
	s.peers[main] = text
}

func (s *Side) set(text string) {
	s.t.Helper()
	if s.dev == nil {
		s.t.Fatal("the machine is down")
	}
	if text = strings.TrimSpace(text); text != "" {
		if err := s.dev.IpcSet(text + "\n"); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *Side) stack() *wgnet.Tun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tun
}

func (s *Side) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	return s.stack().Dial(ctx, to)
}

func (s *Side) Listen(at netip.AddrPort) (net.Listener, error) { return s.stack().Listen(at) }

// World is a main machine and one helper that has joined it.
type World struct {
	Net          *Net
	Clock        *Clock
	Main, Helper *Side
	// Machine is the id of the helper.
	Machine string
}

func New(t testing.TB) *World {
	t.Helper()
	w := &World{Net: NewNet(1), Clock: NewClock(), Machine: ids.New(wire.MachineID)}
	w.Main = w.Net.Up(t, NewKey(t), wire.Main, netip.MustParseAddrPort("192.0.2.1:20001"))
	w.Helper = w.Net.Up(t, NewKey(t), wire.Main.Next(), netip.MustParseAddrPort("198.51.100.2:20001"))
	w.Main.Allow([]wire.Peer{{Key: w.Helper.Key.Public(), Address: w.Helper.Address, Machine: w.Machine}})
	w.Helper.Connect(w.Main.Key.Public(), w.Main.At)
	return w
}
