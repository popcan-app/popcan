package public

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// tube is a tunnel whose other end is a Way.
type tube struct{ w *Way }

func (u tube) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	if to.Port() != wire.PortPublic {
		return nil, wire.ErrAway
	}
	here, there := net.Pipe()
	go func() {
		defer func() { _ = there.Close() }()
		up, err := u.w.Open(ctx, there)
		if err != nil {
			return
		}
		defer func() { _ = up.Close() }()
		go func() { _, _ = io.Copy(up, there) }()
		_, _ = io.Copy(there, up)
	}()
	return here, nil
}

func (tube) Listen(netip.AddrPort) (net.Listener, error) { return nil, wire.ErrAway }

func through(t *testing.T, w *Way, to string) (net.Conn, error) {
	t.Helper()
	c, err := Through(t.Context(), tube{w}, netip.MustParseAddr("10.77.0.2"), netip.MustParseAddrPort(to))
	if err == nil {
		t.Cleanup(func() { _ = c.Close() })
	}
	return c, err
}

func TestOnlyPublicAddressesOpen(t *testing.T) {
	t.Parallel()
	var asked []string
	own := func() []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("203.0.113.9/32"), netip.MustParsePrefix("2a01:4f8::1/128")}
	}
	w := New(Options{Closed: own, Dial: func(_ context.Context, to netip.AddrPort) (net.Conn, error) {
		asked = append(asked, to.String())
		if to.Port() == 81 {
			return nil, io.ErrUnexpectedEOF
		}
		a, b := net.Pipe()
		go func() { _, _ = io.WriteString(b, "hello"); _ = b.Close() }()
		return a, nil
	}})
	for _, to := range []string{"192.168.1.1:80", "10.77.0.1:7400", "10.77.1.53:80", "127.0.0.1:80", "169.254.169.254:80", "100.64.0.1:80", "[fd00::1]:80", "[::ffff:10.0.0.1]:80", "[64:ff9b::a00:1]:80", "0.0.0.0:80", "203.0.113.9:80", "[::ffff:203.0.113.9]:80", "[2a01:4f8::1]:80", "[2002:c0a8:101::1]:80", "[2a01:4f8::5efe:cb00:7109]:80"} {
		if _, err := through(t, w, to); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", to, err)
		}
	}
	if len(asked) != 0 {
		t.Fatalf("asked for %v", asked)
	}
	c, err := through(t, w, "198.51.100.7:80")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(c); string(b) != "hello" {
		t.Errorf("%q", b)
	}
	if _, err := through(t, w, "198.51.100.7:81"); !errors.Is(err, ErrFailed) {
		t.Error(err)
	}
}

func TestTheRealDialerRefusesToo(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if c, err := New(Options{}).o.Dial(t.Context(), netip.MustParseAddrPort(l.Addr().String())); !errors.Is(err, ErrRefused) {
		t.Error(c, err)
	}
}

// mute is a tunnel to a machine that takes a connection and never says how it went.
type mute struct{ closes bool }

func (m mute) Dial(context.Context, netip.AddrPort) (net.Conn, error) {
	here, there := net.Pipe()
	go func() {
		_, _ = readLine(there)
		if m.closes {
			_ = there.Close()
		}
	}()
	return here, nil
}
func (mute) Listen(netip.AddrPort) (net.Listener, error) { return nil, wire.ErrAway }

func TestAMachineThatSaysNothingIsNotAway(t *testing.T) {
	t.Parallel()
	for _, m := range []mute{{true}, {false}} {
		ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
		_, err := Through(ctx, m, netip.MustParseAddr("10.77.0.2"), netip.MustParseAddrPort("198.51.100.7:80"))
		stop()
		if !errors.Is(err, ErrFailed) || errors.Is(err, wire.ErrAway) {
			t.Errorf("%+v: %v", m, err)
		}
	}
}

func resolver(t *testing.T, cut bool) netip.AddrPort {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	at := netip.MustParseAddrPort(pc.LocalAddr().String())
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			a := append(slices.Clone(b[:n]), "over udp"...)
			if a[2] |= 0x80; cut {
				a[2] |= 2
			}
			_, _ = pc.WriteTo(append([]byte{^a[0]}, a[1:]...), from)
			_, _ = pc.WriteTo(a, from)
		}
	}()
	if !cut {
		return at
	}
	l, err := net.Listen("tcp", at.String())
	if err != nil {
		t.Skip("the port is taken")
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		if q, err := readFrame(c); err == nil {
			_ = writeFrame(c, append(q, "over tcp"...))
		}
	}()
	return at
}

func TestNamesAreAnsweredByTheMachine(t *testing.T) {
	t.Parallel()
	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = silent.Close()
	for want, at := range map[string]netip.AddrPort{"over udp": resolver(t, false), "over tcp": resolver(t, true)} {
		w := New(Options{Resolvers: func() []netip.AddrPort {
			return []netip.AddrPort{netip.MustParseAddrPort(silent.LocalAddr().String()), at}
		}})
		c, err := through(t, w, wire.Names.String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		q := append([]byte{7, 8, 1, 0, 0, 1}, make([]byte, 10)...)
		for range 2 {
			if err := writeFrame(c, q); err != nil {
				t.Fatal(err)
			}
			a, err := readFrame(c)
			if err != nil || a[0] != 7 || a[1] != 8 || !bytes.HasSuffix(a, []byte(want)) {
				t.Fatalf("%s: %q %v", want, a, err)
			}
			if want == "over tcp" {
				break
			}
		}
	}
}

func TestAQuestionTooShortOrTooLongEndsTheConnection(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, header - 1, maxQuery + 1} {
		w := New(Options{Resolvers: func() []netip.AddrPort { t.Error("asked"); return nil }})
		c, err := w.Dial(t.Context(), wire.Names)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = c.Write(binary.BigEndian.AppendUint16(nil, uint16(n)))
		_, _ = c.Write(make([]byte, n))
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Errorf("%d bytes were answered", n)
		}
	}
}

func TestResolvers(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(f, []byte("# nameserver 1.1.1.1\nsearch home\nnameserver 192.168.1.1\nnameserver x\nnameserver 0.0.0.0\nnameserver fd00::1\nnameserver 9.9.9.9\nnameserver 8.8.8.8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "[192.168.1.1:53 [fd00::1]:53 9.9.9.9:53]"
	if got := resolvers(f); strings.TrimSpace(netipText(got)) != want {
		t.Errorf("%s", netipText(got))
	}
	if got := resolvers(f + "x"); got != nil {
		t.Error(got)
	}
}

func netipText(list []netip.AddrPort) string {
	out := []string{}
	for _, a := range list {
		out = append(out, a.String())
	}
	return "[" + strings.Join(out, " ") + "]"
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"CONNECT 1.1.1.1:443", "CONNECT [::1]:1", "CONNECT [fe80::1%a]:1", "GET /", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		to, err := parse(s)
		if err != nil {
			return
		}
		if again, err := parse(verb + to.String()); err != nil || again != to {
			t.Errorf("%q: %v %v", s, again, err)
		}
	})
}

func TestTheWayIsFromHereWithoutAMachine(t *testing.T) {
	t.Parallel()
	from := func(name string) Options {
		return Options{Dial: func(context.Context, netip.AddrPort) (net.Conn, error) {
			a, b := net.Pipe()
			go func() { _, _ = io.WriteString(b, name); _ = b.Close() }()
			return a, nil
		}}
	}
	here, there := New(from("here")), New(from("there"))
	for want, machine := range map[string]netip.Addr{"here": {}, "there": netip.MustParseAddr("10.77.0.2")} {
		c, err := here.From(t.Context(), tube{there}, machine, netip.MustParseAddrPort("198.51.100.7:80"))
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(c); string(b) != want {
			t.Errorf("%q from %q", b, want)
		}
	}
}
