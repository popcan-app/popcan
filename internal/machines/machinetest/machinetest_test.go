package machinetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestMain(m *testing.M) {
	runtime.GOMAXPROCS(2)
	os.Exit(m.Run())
}

func echo(t *testing.T, s *Side) {
	t.Helper()
	l, err := s.Listen(netip.AddrPortFrom(s.Address, wire.PortOrders))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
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

func dial(t *testing.T, from, to *Side) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := from.Dial(ctx, netip.AddrPortFrom(to.Address, wire.PortOrders))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	return c
}

func said(t *testing.T, c net.Conn, n int) {
	t.Helper()
	sent := bytes.Repeat([]byte("popcan "), n)
	go func() { _, _ = c.Write(sent) }()
	got := make([]byte, len(sent))
	if _, err := io.ReadFull(c, got); err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("%d bytes came back differently: %v", len(sent), err)
	}
}

func TestBothSidesReachEachOther(t *testing.T) {
	t.Parallel()
	w := New(t)
	echo(t, w.Main)
	echo(t, w.Helper)
	said(t, dial(t, w.Helper, w.Main), 1000)
	said(t, dial(t, w.Main, w.Helper), 1000)
}

func TestAConnectionOutlivesLossAndACut(t *testing.T) {
	t.Parallel()
	w := New(t)
	echo(t, w.Helper)
	c := dial(t, w.Main, w.Helper)
	w.Net.Delay(2 * time.Millisecond)
	w.Net.Lose(5)
	said(t, c, 3000)
	w.Net.Lose(0)
	w.Net.Cut(w.Helper.At, true)
	go func() {
		time.Sleep(300 * time.Millisecond)
		w.Net.Cut(w.Helper.At, false)
	}()
	said(t, c, 100)
	if passed, lost := w.Net.Count(); passed == 0 || lost == 0 {
		t.Fatalf("%d packets passed and %d were lost", passed, lost)
	}
}

func TestAHelperComesBackAfterARestart(t *testing.T) {
	t.Parallel()
	w := New(t)
	echo(t, w.Main)
	old := dial(t, w.Helper, w.Main)
	said(t, old, 1)
	w.Helper.Restart()
	if _, err := io.ReadAll(old); err == nil {
		t.Fatal("a connection of a machine that ended has a clean end")
	}
	said(t, dial(t, w.Helper, w.Main), 10)
	echo(t, w.Helper)
	said(t, dial(t, w.Main, w.Helper), 10)
}

func TestAStrangerIsNotHeard(t *testing.T) {
	t.Parallel()
	w := New(t)
	echo(t, w.Main)
	stranger := w.Net.Up(t, NewKey(t), wire.Main.Next().Next(), netip.MustParseAddrPort("203.0.113.9:20001"))
	stranger.Connect(w.Main.Key.Public(), w.Main.At)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := stranger.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortOrders)); err == nil {
		t.Fatal("a key nobody let in got a connection")
	}
}

func TestAKeyDoesNotSpeakForAnotherAddress(t *testing.T) {
	t.Parallel()
	w := New(t)
	echo(t, w.Main)
	thief := w.Net.Up(t, NewKey(t), w.Helper.Address, netip.MustParseAddrPort("203.0.113.9:20001"))
	thief.Connect(w.Main.Key.Public(), w.Main.At)
	w.Main.Allow([]wire.Peer{
		{Key: w.Helper.Key.Public(), Address: w.Helper.Address, Machine: w.Machine},
		{Key: thief.Key.Public(), Address: w.Helper.Address.Next(), Machine: "m_aaaaaaaaaaaaaaaa"},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := thief.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortOrders)); err == nil {
		t.Fatal("a machine spoke with the address of another one")
	}
	said(t, dial(t, w.Helper, w.Main), 1)
}

func TestJoining(t *testing.T) {
	t.Parallel()
	n, clock := NewNet(1), NewClock()
	at := netip.MustParseAddrPort("192.0.2.1:20001")
	main := n.Up(t, NewKey(t), wire.Main, at)
	desk := NewDesk(main.Key.Public(), clock, at.String())
	if _, err := desk.Hello(t.Context()); !errors.Is(err, wire.ErrClosed) {
		t.Fatal(err)
	}
	code := desk.NewCode(t)
	allow := func() {
		t.Helper()
		peers, err := desk.Peers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		main.Allow(peers)
	}
	allow()
	l, err := main.Listen(netip.AddrPortFrom(wire.Main, wire.PortOrders))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := netip.MustParseAddrPort(r.RemoteAddr).Addr()
		peers, _ := desk.Peers(r.Context())
		for _, p := range peers {
			if p.Address != who {
				continue
			}
			if p.Machine != "" || r.URL.Path != wire.JoinPath {
				_, _ = io.WriteString(w, p.Machine)
				return
			}
			var j wire.Join
			if err := wire.Decode(r.Body, wire.MaxMessage, &j); err != nil {
				_ = json.NewEncoder(w).Encode(wire.Say(nil, err))
				return
			}
			_ = json.NewEncoder(w).Encode(wire.Say(desk.Join(r.Context(), p.Key, j)))
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	call := func(s *Side, path string, body any) []byte {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return s.Dial(ctx, netip.MustParseAddrPort(addr))
		}}}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+netip.AddrPortFrom(wire.Main, wire.PortOrders).String()+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		res, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		out, err := io.ReadAll(io.LimitReader(res.Body, wire.MaxAnswer))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	join := func(key wire.Key) (wire.Joined, error) {
		t.Helper()
		hello, err := desk.Hello(t.Context())
		if err == nil && !code.Fits(hello.Main) {
			t.Fatal("the main machine is somebody else")
		}
		s := n.Up(t, code.Key(main.Key.Public()), code.Address(main.Key.Public()), netip.MustParseAddrPort("198.51.100.2:20001"))
		defer s.Down()
		s.Connect(main.Key.Public(), at)
		var a wire.Answer
		if err := wire.Decode(bytes.NewReader(call(s, wire.JoinPath, wire.Join{Protocol: wire.Protocol, Key: key, Facts: wire.Facts{Protocol: wire.Protocol, Arch: "arm64"}})), wire.MaxAnswer, &a); err != nil {
			t.Fatal(err)
		}
		return wire.Hear[wire.Joined](a)
	}

	key := NewKey(t)
	got, err := join(key.Public())
	if err != nil || got.Check() != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if again, err := join(key.Public()); err != nil || again.Machine != got.Machine {
		t.Fatalf("%+v %v", again, err)
	}
	if _, err := join(NewKey(t).Public()); !errors.Is(err, wire.ErrClosed) {
		t.Fatal(err)
	}

	allow()
	helper := n.Up(t, key, got.Address, netip.MustParseAddrPort("198.51.100.2:20001"))
	helper.Connect(got.Main, netip.MustParseAddrPort(got.UDP[0]))
	if who := string(call(helper, "/who", nil)); who != got.Machine {
		t.Fatalf("the main machine takes %s for %q", got.Machine, who)
	}

	clock.Advance(wire.CodeLives)
	if peers, err := desk.Peers(t.Context()); err != nil || len(peers) != 1 || peers[0].Machine != got.Machine {
		t.Fatalf("%+v %v", peers, err)
	}
	changed := desk.Changed()
	desk.Remove(got.Machine)
	<-changed
	allow()
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := helper.Dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortOrders)); err == nil {
		t.Fatal("a removed machine still gets in")
	}
}

func TestARemovedMachineDoesNotComeBackWithItsCode(t *testing.T) {
	t.Parallel()
	main := NewKey(t).Public()
	desk := NewDesk(main, NewClock())
	by := desk.NewCode(t).Key(main).Public()
	join := func(key wire.Key) (wire.Joined, error) {
		return desk.Join(t.Context(), by, wire.Join{Protocol: wire.Protocol, Key: key, Facts: wire.Facts{Protocol: wire.Protocol}})
	}
	for _, key := range []wire.Key{by, main} {
		if _, err := join(key); !errors.Is(err, wire.ErrMessage) {
			t.Fatalf("a key that is no machine's joined: %v", err)
		}
	}
	key := NewKey(t).Public()
	got, err := join(key)
	if err != nil {
		t.Fatal(err)
	}
	desk.Remove(got.Machine)
	if _, err := join(key); !errors.Is(err, wire.ErrClosed) {
		t.Fatalf("a removed machine joined again: %v", err)
	}
	if peers, err := desk.Peers(t.Context()); err != nil || len(peers) != 0 {
		t.Fatalf("%+v %v", peers, err)
	}
}
