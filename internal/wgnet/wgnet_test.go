package wgnet

import (
	"context"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"
)

var (
	left  = netip.MustParseAddr("10.9.0.1")
	right = netip.MustParseAddr("10.9.0.2")
)

func pair(t *testing.T) (a, b *Tun) {
	t.Helper()
	var ends [2]*Tun
	for i, addr := range []netip.Addr{left, right} {
		end, err := New([]netip.Addr{addr}, 1280)
		if err != nil {
			t.Fatal(err)
		}
		ends[i] = end
	}
	var wg sync.WaitGroup
	for i := range ends {
		from, to := ends[i], ends[1-i]
		wg.Go(func() {
			bufs, sizes := [][]byte{make([]byte, 1500)}, []int{0}
			for {
				if _, err := from.Read(bufs, sizes, 0); err != nil {
					return
				}
				_, _ = to.Write([][]byte{bufs[0][:sizes[0]]}, 0)
			}
		})
	}
	t.Cleanup(func() {
		_, _ = ends[0].Close(), ends[1].Close()
		wg.Wait()
	})
	return ends[0], ends[1]
}

func TestBothEndsDialAndListen(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, c := range []struct {
		dials, listens *Tun
		at             netip.AddrPort
		from           netip.Addr
	}{{a, b, netip.AddrPortFrom(right, 7400), left}, {b, a, netip.AddrPortFrom(left, 7400), right}} {
		l, err := c.listens.Listen(c.at)
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan net.Conn, 1)
		go func() {
			if s, err := l.Accept(); err == nil {
				got <- s
			}
		}()
		conn, err := c.dials.Dial(ctx, c.at)
		if err != nil {
			t.Fatal(err)
		}
		served := <-got
		who, err := netip.ParseAddrPort(served.RemoteAddr().String())
		if err != nil || who.Addr() != c.from {
			t.Fatalf("the caller is %v, want %v", served.RemoteAddr(), c.from)
		}
		if _, err := conn.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		if b, err := io.ReadAll(served); err != nil || string(b) != "hello" {
			t.Fatalf("%q %v", b, err)
		}
		_ = served.Close()
		_ = l.Close()
	}
}

func TestListenRefusesWhatIsNotFree(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	at := netip.AddrPortFrom(left, 7400)
	l, err := a.Listen(at)
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []netip.AddrPort{at, netip.AddrPortFrom(right, 7401)} {
		if l, err := a.Listen(other); err == nil {
			_ = l.Close()
			t.Errorf("%v is open", other)
		}
	}
	ended := make(chan error, 1)
	go func() {
		_, err := l.Accept()
		ended <- err
	}()
	_ = l.Close()
	if err := <-ended; err == nil {
		t.Fatal("a closed listener still accepts")
	}
}

func TestADialNobodyAnswersIsRefused(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	if c, err := a.Dial(t.Context(), netip.AddrPortFrom(right, 9)); err == nil || c != nil {
		t.Fatal(c, err)
	}
}

func TestAnAnswerCountsOnlyForTheLastQuestion(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	a.Measure(right, 1)
	for end := time.Now().Add(10 * time.Second); a.Measured(right).IsZero(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no answer")
		}
	}
	late := echo(right, left, 1, 1280)
	late[20] = 0
	a.Measure(left.Next().Next(), 2)
	a.mu.Lock()
	a.measured[right] = measured{id: 2}
	a.mu.Unlock()
	if !a.answer(late) || !a.Measured(right).IsZero() {
		t.Fatal("an answer to an earlier question counts")
	}
	if a.answer(late[:1200]) || a.answer(echo(right, left, 2, 1280)) {
		t.Fatal("a packet that is no answer is taken")
	}
}
