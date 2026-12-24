package soundport

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
)

func open(t *testing.T) *Port {
	t.Helper()
	p, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func route(t *testing.T, p *Port, remote string, hosts ...string) *Route {
	t.Helper()
	r, err := p.Open()
	if err != nil {
		t.Fatal(err)
	}
	var at []netip.Addr
	for _, h := range hosts {
		at = append(at, netip.MustParseAddr(h))
	}
	var to netip.AddrPort
	if remote != "" {
		to = netip.MustParseAddrPort(remote)
	}
	r.Expect(to, at)
	return r
}

func TestSoundFindsItsCall(t *testing.T) {
	t.Parallel()
	const host = "192.0.2.9"
	p := open(t)
	now := time.Unix(1_800_000_000, 0)
	p.now = func() time.Time { return now }
	at := func(s string) *Route { return p.find(netip.MustParseAddrPort(s), 0) }

	a := route(t, p, host+":4000", host)
	b := route(t, p, host+":4002", host)
	if at(host+":4000") != a || at(host+":4002") != b {
		t.Fatal("two calls of one provider are mixed up")
	}
	if at(host+":5000") != nil {
		t.Fatal("sound that may belong to either call was given to one")
	}
	if at("192.0.2.66:4000") != nil {
		t.Fatal("a stranger's packet reached a call")
	}
	a.Latch(netip.MustParseAddrPort(host + ":4000"))
	if at(host+":5000") != b {
		t.Fatal("the call behind NAT is not found")
	}
	b.Latch(netip.MustParseAddrPort("[::ffff:" + host + "]:5000"))
	if at(host+":4002") != nil || at(host+":5000") != b {
		t.Fatal("a call changed its source")
	}
	_ = a.Close()
	c := route(t, p, host+":4004", host)
	if at(host+":4000") != nil {
		t.Fatal("late sound of an ended call reached the next one")
	}
	now = now.Add(lateFor)
	if at(host+":4000") != c {
		t.Fatal("the port of an ended call stays closed")
	}
	quiet, err := p.Open()
	if err != nil {
		t.Fatal(err)
	}
	if r := at(host + ":4004"); r != c || r == quiet {
		t.Fatal("a call that is not answered took sound")
	}
}

func TestCallsFromOneSourceAreToldApartByTheirStream(t *testing.T) {
	t.Parallel()
	const host = "192.0.2.9"
	src := netip.MustParseAddrPort(host + ":4000")
	p := open(t)
	send := func(ssrc byte) { p.packet([]byte{0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, ssrc}, src) }
	got := func(r *Route) int {
		n := len(r.in)
		for range n {
			<-r.in
		}
		return n
	}

	a := route(t, p, src.String(), host)
	send(1)
	a.Latch(src)
	b := route(t, p, src.String(), host)
	send(1)
	send(2)
	if got(a) != 2 || got(b) != 1 {
		t.Fatal("a second call from the same source was mixed with the first")
	}
	b.Latch(src)
	send(1)
	send(2)
	send(3)
	if got(a) != 1 || got(b) != 1 {
		t.Fatal("two calls from the same source are mixed up")
	}
	_ = b.Close()
	send(3)
	if got(a) != 1 {
		t.Fatal("a call lost its sound when its stream changed")
	}
	_ = a.Close()

	next := route(t, p, "10.0.0.5:4000", host)
	send(3)
	if got(next) != 0 {
		t.Fatal("late sound of an ended call reached the next one")
	}
	send(4)
	if got(next) != 1 {
		t.Fatal("a phone that calls again from the same port is not heard")
	}
}

func TestARouteCarriesPackets(t *testing.T) {
	t.Parallel()
	p := open(t)
	peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peer.Close() }()
	from := peer.LocalAddr().(*net.UDPAddr).AddrPort()
	r := route(t, p, from.String())
	if r.Port() != p.Number() || r.Port() == 0 || !p.Loopback() {
		t.Fatal(r.Port())
	}
	if _, err := r.WriteToUDPAddrPort([]byte("out"), from); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 16)
	_ = peer.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, src, err := peer.ReadFromUDPAddrPort(b)
	if err != nil || string(b[:n]) != "out" || int(src.Port()) != p.Number() {
		t.Fatal(err)
	}
	if _, err := peer.WriteToUDPAddrPort([]byte("\x80in"), src); err != nil {
		t.Fatal(err)
	}
	if n, got, err := r.ReadFromUDPAddrPort(b); err != nil || string(b[:n]) != "\x80in" || got != from {
		t.Fatal(err)
	}
	_ = p.Close()
	if _, _, err := r.ReadFromUDPAddrPort(b); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	if _, err := r.WriteToUDPAddrPort(b, from); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	if _, err := p.Open(); !errors.Is(err, voice.ErrClosed) {
		t.Fatal(err)
	}
}

func TestRoutesAreCapped(t *testing.T) {
	t.Parallel()
	p := open(t)
	var last *Route
	for range maxRoutes {
		last = route(t, p, "")
	}
	if _, err := p.Open(); !errors.Is(err, voice.ErrTooMany) {
		t.Fatal(err)
	}
	_ = last.Close()
	_ = last.Close()
	if _, err := p.Open(); err != nil {
		t.Fatal(err)
	}
}

func TestTheHolderFollowsTheNumber(t *testing.T) {
	t.Parallel()
	free := func() int {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		return c.LocalAddr().(*net.UDPAddr).Port
	}
	n := free()
	h := NewHolder("127.0.0.1", func(context.Context) int { return n }, nil)
	first, err := h.Get(t.Context())
	if err != nil || first.Number() != n {
		t.Fatal(err)
	}
	if again, _ := h.Get(t.Context()); again != first {
		t.Fatal("opened twice")
	}
	r := route(t, first, "")
	n = free()
	second, err := h.Get(t.Context())
	if err != nil || second.Number() != n {
		t.Fatal(err)
	}
	if _, _, err := r.ReadFromUDPAddrPort(nil); !errors.Is(err, net.ErrClosed) {
		t.Fatal("the old port is still open")
	}
	_ = h.Close()
	if _, err := h.Get(t.Context()); !errors.Is(err, voice.ErrClosed) {
		t.Fatal(err)
	}
}
