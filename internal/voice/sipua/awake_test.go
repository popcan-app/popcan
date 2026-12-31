package sipua

import (
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

// forgetful is a router that lets packets of the server in only for a while after the last one that went out.
type forgetful struct {
	near, far *net.UDPConn
	keeps     time.Duration
	mu        sync.Mutex
	last      time.Time
	phone     netip.AddrPort
	empty     int
}

func (r *forgetful) out(to netip.AddrPort) {
	buf := make([]byte, 4096)
	for {
		n, from, err := r.near.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		r.mu.Lock()
		r.last, r.phone = time.Now(), from
		if strings.TrimSpace(string(buf[:n])) == "" {
			r.empty++
		}
		r.mu.Unlock()
		_, _ = r.far.WriteToUDPAddrPort(buf[:n], to)
	}
}

func (r *forgetful) in() {
	buf := make([]byte, 4096)
	for {
		n, err := r.far.Read(buf)
		if err != nil {
			return
		}
		r.mu.Lock()
		open, phone := time.Since(r.last) < r.keeps, r.phone
		r.mu.Unlock()
		if open {
			_, _ = r.near.WriteToUDPAddrPort(buf[:n], phone)
		}
	}
}

func (r *forgetful) kept() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.empty
}

func forget(t *testing.T, to int, keeps time.Duration) (*forgetful, int) {
	t.Helper()
	r := &forgetful{keeps: keeps}
	for _, c := range []**net.UDPConn{&r.near, &r.far} {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		*c = conn
	}
	go r.out(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(to)))
	go r.in()
	return r, r.near.LocalAddr().(*net.UDPAddr).Port
}

func TestALineOverUDPKeepsTheWayInOpen(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{Challenge: true})
	a := f.Account(siptest.ID, false)
	r, port := forget(t, f.UDPPort(), time.Second)
	a.Port = port
	p := newPhone(t, Options{Awake: 100 * time.Millisecond}, f)
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	time.Sleep(1500 * time.Millisecond)
	if r.kept() == 0 {
		t.Fatal("no packet kept the way open")
	}
	if _, err := f.Call(ctxFor(t), voicetest.Call{From: "+15550100", To: "+15550199"}); err != nil {
		t.Fatal(err)
	}
	select {
	case o := <-p.Incoming():
		_ = o.Reject(t.Context(), voice.RejectBusy)
	case <-time.After(waitLong):
		t.Fatal("the call did not arrive")
	}
}

func TestALineSeenAtItsOwnAddressSendsNothing(t *testing.T) {
	t.Parallel()
	tr := &trunk{contactHost: "192.0.2.4", contactPort: 5000, viaHost: "192.0.2.4", viaPort: 5000}
	if tr.translatedLocked() {
		t.Fatal("translated")
	}
	tr.contactPort = 5001
	if !tr.translatedLocked() {
		t.Fatal("another port is a translation")
	}
}

func TestTheAddressForTheSound(t *testing.T) {
	t.Parallel()
	public := netip.MustParseAddr("198.51.100.7")
	for name, c := range map[string]struct {
		seen, server   string
		registered     bool
		unseen, public bool
		want           string
	}{
		"seen in the home":                {"192.168.178.23", "192.168.178.1", true, false, false, "192.168.178.23"},
		"in the home before the other":    {"192.168.178.23", "192.168.178.1", true, false, true, "192.168.178.23"},
		"behind a server in the internet": {"10.0.0.9", "192.0.2.1", true, false, true, "198.51.100.7"},
		"seen in the internet":            {"192.0.2.4", "192.0.2.1", true, false, false, "127.0.0.1"},
		"in the internet, one is set":     {"192.0.2.4", "192.0.2.1", true, false, true, "198.51.100.7"},
		"not signed in":                   {"10.88.0.2", "10.88.0.1", false, false, true, "198.51.100.7"},
		"the server said nothing":         {"10.88.0.2", "10.88.0.1", true, true, true, "198.51.100.7"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := &trunk{contactHost: c.seen, peer: netip.MustParseAddr(c.server), registered: c.registered, unseen: c.unseen}
			var m voice.Media
			if c.public {
				m.PublicIP = public
			}
			if got := soundAddr(m, tr.soundLocked(), netip.MustParseAddr("127.0.0.1")); got.String() != c.want {
				t.Fatal(got)
			}
		})
	}
}
