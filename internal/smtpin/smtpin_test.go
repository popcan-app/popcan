package smtpin

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gosmtp "github.com/emersion/go-smtp"
)

type sink struct {
	mu   sync.Mutex
	got  [][]byte
	to   [][]string
	fail error
}

func (s *sink) Accept(_ context.Context, rcpt string) bool {
	return strings.HasSuffix(rcpt, "@alias.example") || rcpt == "inbox@example.com"
}

func (s *sink) Deliver(_ context.Context, _ string, rcpts []string, raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.got = append(s.got, raw)
	s.to = append(s.to, rcpts)
	return nil
}

func start(t *testing.T, o Options) (*Listener, string) {
	t.Helper()
	l := New(o)
	if err := l.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, l.Addr().String()
}

func dial(t *testing.T, addr string) *gosmtp.Client {
	t.Helper()
	c, err := gosmtp.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Hello("client.example"); err != nil {
		t.Fatal(err)
	}
	return c
}

func code(err error) int {
	if se, ok := errors.AsType[*gosmtp.SMTPError](err); ok {
		return se.Code
	}
	return 0
}

const msg = "From: a@example.org\r\nTo: x@alias.example\r\nSubject: hi\r\n\r\nhello\r\n"

func send(c *gosmtp.Client, from string, to []string, body string) error {
	if err := c.Mail(from, nil); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r, nil); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(body)); err != nil {
		return err
	}
	return w.Close()
}

func TestDeliversOnlyToAcceptedAddresses(t *testing.T) {
	s := &sink{}
	_, addr := start(t, Options{Sink: s, MaxBytes: 4096, MaxRecipients: 3})
	c := dial(t, addr)
	if err := send(c, "A@Example.org", []string{"X@Alias.Example", "x@alias.example", "inbox@example.com"}, msg); err != nil {
		t.Fatal(err)
	}
	if len(s.got) != 1 || strings.Join(s.to[0], ",") != "x@alias.example,inbox@example.com" {
		t.Fatalf("delivered %d to %v", len(s.got), s.to)
	}
	if err := send(c, "", []string{"y@alias.example"}, msg); err != nil {
		t.Fatalf("bounce sender: %v", err)
	}
	attacks := map[string]struct {
		from string
		to   []string
		body string
		want int
	}{
		"open relay":         {"a@example.org", []string{"victim@example.net"}, msg, 550},
		"relay via percent":  {"a@example.org", []string{"victim%example.net@alias.example.net"}, msg, 550},
		"source route":       {"a@example.org", []string{"@alias.example:victim@example.net"}, msg, 550},
		"bad sender":         {"a b@example.org", []string{"x@alias.example"}, msg, 501},
		"oversize":           {"a@example.org", []string{"x@alias.example"}, msg + strings.Repeat("x", 5000), 552},
		"too many":           {"a@example.org", []string{"a@alias.example", "b@alias.example", "c@alias.example", "d@alias.example"}, msg, 452},
		"crlf in recipient":  {"a@example.org", []string{"x@alias.example\r\nRCPT TO:<victim@example.net>"}, msg, -1},
		"quoted local part":  {"a@example.org", []string{"\"x y\"@alias.example"}, msg, 553},
		"ip literal":         {"a@example.org", []string{"x@[127.0.0.1]"}, msg, 553},
		"trailing dot":       {"a@example.org", []string{"x@alias.example."}, msg, 553},
		"no data recipients": {"a@example.org", nil, msg, 502},
	}
	for name, at := range attacks {
		c := dial(t, addr)
		err := send(c, at.from, at.to, at.body)
		if at.want == -1 {
			if err == nil {
				t.Errorf("%s: accepted", name)
			}
			continue
		}
		if name == "oversize" && code(err) == 451 {
			continue
		}
		if code(err) != at.want {
			t.Errorf("%s: %v, want %d", name, err, at.want)
		}
	}
	if len(s.got) != 2 {
		t.Fatalf("attacks delivered mail: %d", len(s.got))
	}
}

func TestSinkErrors(t *testing.T) {
	s := &sink{fail: ErrRejected}
	_, addr := start(t, Options{Sink: s})
	if err := send(dial(t, addr), "a@example.org", []string{"x@alias.example"}, msg); code(err) != 554 {
		t.Fatalf("permanent: %v", err)
	}
	s.fail = errors.New("database busy")
	if err := send(dial(t, addr), "a@example.org", []string{"x@alias.example"}, msg); code(err) != 451 {
		t.Fatalf("temporary: %v", err)
	}
}

func TestRateAndConnectionLimits(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	s := &sink{}
	_, addr := start(t, Options{Sink: s, PerMinute: 2, MaxConns: 1, Now: clock})
	c := dial(t, addr)
	for i := range 2 {
		if err := send(c, "a@example.org", []string{"x@alias.example"}, msg); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	if err := send(c, "a@example.org", []string{"x@alias.example"}, msg); code(err) != 421 {
		t.Fatalf("rate: %v", err)
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.HasPrefix(line, "421") {
		t.Fatalf("second connection got %q", line)
	}
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	if err := send(c, "a@example.org", []string{"x@alias.example"}, msg); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

func TestRateSurvivesAddressRotation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := New(Options{Sink: &sink{}, PerMinute: 2, GlobalPerMinute: maxPeers + 100, Now: func() time.Time { return now }})
	busy := netip.MustParseAddr("192.0.2.1")
	for range 2 {
		if !l.allow(busy) {
			t.Fatal("busy peer refused under its limit")
		}
	}
	for i := range 3 {
		if l.allow(netip.MustParseAddr("2001:db8::"+strconv.Itoa(i+1))) != (i < 2) {
			t.Fatalf("addresses of one IPv6 /64 counted apart at %d", i)
		}
	}
	for i := range maxPeers + 10 {
		l.allow(netip.AddrFrom4([4]byte{198, 18, byte(i >> 8), byte(i)}))
	}
	if l.allow(busy) {
		t.Fatal("a full peer table reset the busy peer's count")
	}
	if l.allow(netip.MustParseAddr("2001:db8:0:1::1")) {
		t.Fatal("a new peer was admitted while the table is full")
	}
	now = now.Add(time.Minute)
	if !l.allow(busy) {
		t.Fatal("busy peer refused in a new window")
	}
}

func TestGlobalRate(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := New(Options{Sink: &sink{}, PerMinute: 5, GlobalPerMinute: 10, Now: func() time.Time { return now }})
	ok := 0
	for i := range 50 {
		if l.allow(netip.AddrFrom4([4]byte{198, 51, 100, byte(i)})) {
			ok++
		}
	}
	if ok != 10 {
		t.Fatalf("admitted %d messages, global cap is 10", ok)
	}
}

func TestListenRestart(t *testing.T) {
	l := New(Options{Sink: &sink{}})
	if l.Addr() != nil {
		t.Fatal("listening before Listen")
	}
	if err := l.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	first := l.Addr().String()
	if err := l.Listen("127.0.0.1:0"); err != nil || l.Addr().String() != first {
		t.Fatalf("same address restarted: %v", err)
	}
	if err := l.Listen("127.0.0.1:1"); err == nil {
		_ = l.Close()
		t.Skip("port 1 is free here")
	}
	if l.Addr() != nil {
		t.Fatal("old listener kept after a failed restart")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Listen("not an address"); err == nil {
		t.Fatal("bad address accepted")
	}
}

func FuzzCleanAddress(f *testing.F) {
	for _, s := range []string{"a@example.com", "<a@example.com>", "a@@b", "\"x\"@y", "a@b..c", "\x00@x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := CleanAddress(s)
		if !ok {
			return
		}
		if len(got) > maxAddress || strings.ContainsAny(got, " \r\n<>\"") || strings.Count(got, "@") != 1 {
			t.Fatalf("CleanAddress(%q) = %q", s, got)
		}
		if again, ok := CleanAddress(got); !ok || again != got {
			t.Fatalf("not stable: %q", got)
		}
	})
}
