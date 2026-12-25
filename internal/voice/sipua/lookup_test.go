package sipua

import (
	"context"
	"crypto/tls"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func waitRegistered(t *testing.T, p *Phone) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if r := p.Registrations(); len(r) == 1 && r[0].State == voice.RegRegistered {
			return
		}
	}
	t.Fatalf("not registered: %+v", p.Registrations())
}

func TestAServerThatMovedIsFoundAgain(t *testing.T) {
	t.Parallel()
	far := siptest.New(t, siptest.Options{})
	var asked atomic.Int32
	p := newPhone(t, Options{
		TLS: &tls.Config{RootCAs: far.RootCAs(), ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12},
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			if asked.Add(1) == 1 {
				return []netip.Addr{netip.IPv6Loopback()}, nil
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	}, far)
	a := far.Account("a", true)
	a.Host = "pbx.example.com"
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	n := asked.Load()
	time.Sleep(300 * time.Millisecond)
	if asked.Load() != n {
		t.Error("a server that answers is looked up again")
	}
}

func TestTheAddressTaken(t *testing.T) {
	t.Parallel()
	one, two, six := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("2001:db8::1")
	for _, c := range []struct {
		ips    []netip.Addr
		was    netip.Addr
		silent bool
		want   netip.Addr
	}{
		{[]netip.Addr{six, one}, netip.Addr{}, false, one},
		{[]netip.Addr{six, two}, one, true, two},
		{[]netip.Addr{two, one}, one, false, one},
		{[]netip.Addr{one, two}, one, true, two},
		{[]netip.Addr{one, two}, two, true, one},
		{[]netip.Addr{one}, one, true, one},
	} {
		if got := pickAddr(c.ips, c.was, c.silent); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestAMovedServerGetsASocketThatReachesIt(t *testing.T) {
	t.Parallel()
	at := netip.IPv6Loopback()
	p := newPhone(t, Options{Lookup: func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{at}, nil }}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr := &trunk{p: p, ctx: ctx, acc: voice.Account{ID: "a", Host: "pbx.example.com", Transport: voice.UDP, Username: "1001"}}
	if err := tr.ensureStack(); err != nil {
		t.Fatal(err)
	}
	old := tr.st
	at = netip.MustParseAddr("127.0.0.1")
	if err := tr.ensureStack(); err != nil || tr.st != old {
		t.Fatalf("looked up without a failure: %v", err)
	}
	tr.set(voice.RegFailed, voice.RegTimeout, time.Time{})
	if err := tr.ensureStack(); err != nil {
		t.Fatal(err)
	}
	defer tr.st.close()
	if tr.st == old || tr.peer != at || tr.contactHost != "127.0.0.1" || tr.dest != "127.0.0.1:5060" {
		t.Fatalf("%s %s %s", tr.peer, tr.contactHost, tr.dest)
	}
}
