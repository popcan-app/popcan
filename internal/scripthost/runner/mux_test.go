package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type muxFrame struct {
	id   uint32
	kind byte
	data []byte
}

func put(w io.Writer, id uint32, kind byte, data []byte) error {
	b := binary.BigEndian.AppendUint32(nil, id)
	b = append(b, kind)
	b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
	_, err := w.Write(append(b, data...))
	return err
}

type fakeLink struct {
	mu     sync.Mutex
	dials  int
	err    error
	hold   chan struct{}
	handle func(peer net.Conn, f muxFrame) bool
	peers  []net.Conn
}

func (l *fakeLink) Dial(ctx context.Context) (io.ReadWriteCloser, error) {
	l.mu.Lock()
	l.dials++
	err, hold := l.err, l.hold
	l.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	here, peer := net.Pipe()
	l.mu.Lock()
	l.peers = append(l.peers, peer)
	l.mu.Unlock()
	go l.serve(peer)
	return here, nil
}

func (l *fakeLink) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dials
}

func (l *fakeLink) last() net.Conn {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.peers[len(l.peers)-1]
}

func (l *fakeLink) serve(peer net.Conn) {
	defer peer.Close()
	for {
		id, kind, data, err := readMuxFrame(peer)
		if err != nil || l.handle != nil && l.handle(peer, muxFrame{id, kind, data}) {
			if err != nil {
				return
			}
			continue
		}
		switch {
		case kind == typeClose:
			err = put(peer, id, typeClose, []byte("crash"))
		case kind == typeData && id == 1:
			var b bytes.Buffer
			_ = writeFrame(&b, map[string]string{"kind": kindDone})
			err = put(peer, id, typeData, b.Bytes())
		case kind == typeData:
			err = put(peer, id, typeData, data)
		}
		if err != nil {
			return
		}
	}
}

func poolOn(t *testing.T, l *fakeLink, o Options) *Pool {
	t.Helper()
	p := NewPool(l, o)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func start(t *testing.T, p *Pool) Conn {
	t.Helper()
	c, err := p.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func echo(t *testing.T, c Conn, s string) {
	t.Helper()
	if _, err := io.WriteString(c, s); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(s))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != s {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
}

func TestSessionsInterleave(t *testing.T) {
	t.Parallel()
	l := &fakeLink{}
	p := poolOn(t, l, Options{})
	var wg sync.WaitGroup
	for i := range 8 {
		c := start(t, p)
		wg.Go(func() {
			defer c.Close()
			for range 20 {
				echo(t, c, strings.Repeat(string(rune('a'+i)), 1000*(i+1)))
			}
		})
	}
	wg.Wait()
	if l.count() != 1 {
		t.Fatalf("%d links", l.count())
	}
}

func TestLargeWritesAreCut(t *testing.T) {
	t.Parallel()
	p := poolOn(t, &fakeLink{}, Options{})
	c := start(t, p)
	defer c.Close()
	echo(t, c, strings.Repeat("x", 2*maxData+17))
}

func TestOverflowEndsOnlyItsSession(t *testing.T) {
	t.Parallel()
	flood := make(chan struct{})
	l := &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
		if f.kind != typeData || string(f.data) != "flood" {
			return false
		}
		go func() {
			defer close(flood)
			for range maxBuffered/maxData + 2 {
				if put(peer, f.id, typeData, make([]byte, maxData)) != nil {
					return
				}
			}
		}()
		return true
	}}
	p := poolOn(t, l, Options{})
	bad, good := start(t, p), start(t, p)
	defer good.Close()
	if _, err := io.WriteString(bad, "flood"); err != nil {
		t.Fatal(err)
	}
	<-flood
	if n, err := io.Copy(io.Discard, bad); !errors.Is(err, errOverflow) || n > maxBuffered {
		t.Fatal(n, err)
	}
	echo(t, good, "still here")
}

func TestLostLinkEndsEverySessionAndIsDialledAgain(t *testing.T) {
	t.Parallel()
	l := &fakeLink{}
	p := poolOn(t, l, Options{})
	a, b := start(t, p), start(t, p)
	echo(t, a, "x")
	_ = l.last().Close()
	for _, c := range []Conn{a, b} {
		if _, err := c.Read(make([]byte, 1)); !errors.Is(err, errLink) {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("x")); !errors.Is(err, errLink) {
			t.Fatal(err)
		}
		_ = c.Close()
	}
	c := start(t, p)
	defer c.Close()
	echo(t, c, "back")
	if l.count() != 2 {
		t.Fatalf("%d links", l.count())
	}
}

func TestIdleSupervisorIsLetGo(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const idle = time.Minute
		l := &fakeLink{}
		p := poolOn(t, l, Options{Idle: idle})
		c := start(t, p)
		m, _ := p.current()
		let := func() bool {
			synctest.Wait()
			select {
			case <-m.gone:
				return true
			default:
				return false
			}
		}
		time.Sleep(5 * idle)
		if let() {
			t.Fatal("a busy supervisor was let go")
		}
		echo(t, c, "x")
		_ = c.Close()
		time.Sleep(idle - time.Second)
		if let() {
			t.Fatal("the supervisor went too early")
		}
		time.Sleep(time.Second)
		if !let() {
			t.Fatal("the idle supervisor stays")
		}
		c = start(t, p)
		defer c.Close()
		echo(t, c, "again")
		if l.count() != 2 {
			t.Fatalf("%d links", l.count())
		}
	})
}

func TestCancelledOpen(t *testing.T) {
	t.Parallel()
	l := &fakeLink{hold: make(chan struct{})}
	p := poolOn(t, l, Options{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(l.hold)
	c := start(t, p)
	defer c.Close()
	if l.count() != 1 {
		t.Fatalf("the start was given up with its caller: %d links", l.count())
	}
}

func TestASlowStartSaysSo(t *testing.T) {
	t.Parallel()
	l := &fakeLink{hold: make(chan struct{})}
	p := poolOn(t, l, Options{Wait: 20 * time.Millisecond})
	h := New(p)
	for range 3 {
		_, err := h.Describe(t.Context(), scripthost.Files{"index.ts": "1"}, "index.ts", scripthost.Env{Limits: scripthost.Limits{Timeout: time.Millisecond}})
		if !errors.Is(err, scripthost.ErrUnavailable) || !strings.Contains(err.Error(), "still starting") {
			t.Fatal(err)
		}
	}
	if l.count() != 1 {
		t.Fatalf("%d starts at once", l.count())
	}
	close(l.hold)
	for deadline := time.Now().Add(5 * time.Second); ; {
		c, err := p.Start(t.Context())
		if err == nil {
			_ = c.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}

func TestAFailedStartIsTriedAgain(t *testing.T) {
	t.Parallel()
	l := &fakeLink{err: errors.New("no engine")}
	p := poolOn(t, l, Options{})
	if _, err := p.Start(t.Context()); !errors.Is(err, scripthost.ErrUnavailable) || !strings.Contains(err.Error(), "no engine") {
		t.Fatal(err)
	}
	l.mu.Lock()
	l.err = nil
	l.mu.Unlock()
	_ = start(t, p).Close()
}

func TestStreamIDsWrapAndSkipOpenOnes(t *testing.T) {
	t.Parallel()
	p := poolOn(t, &fakeLink{}, Options{})
	first := start(t, p).(*stream)
	defer first.Close()
	first.m.mu.Lock()
	first.m.next = math.MaxUint32 - 1
	first.m.mu.Unlock()
	seen := map[uint32]bool{first.id: true}
	for range 5 {
		c := start(t, p).(*stream)
		defer c.Close()
		if seen[c.id] {
			t.Fatalf("stream %d is used twice", c.id)
		}
		seen[c.id] = true
		if c.id != 1 {
			echo(t, c, "x")
		}
	}
}

func TestAStuckSupervisorIsReplaced(t *testing.T) {
	t.Parallel()
	for name, stuck := range map[string]func(net.Conn, muxFrame) bool{
		"ignores the end of a session": func(_ net.Conn, f muxFrame) bool { return f.kind == typeClose && f.id > 1 },
		"stops reading": func(_ net.Conn, f muxFrame) bool {
			if f.id > 1 && f.kind == typeData {
				select {}
			}
			return false
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := &fakeLink{handle: stuck}
			p := poolOn(t, l, Options{})
			c := start(t, p)
			m := c.(*stream).m
			m.mu.Lock()
			m.grace = 50 * time.Millisecond
			m.mu.Unlock()
			if name == "stops reading" {
				_, _ = c.Write(make([]byte, 10))
				if _, err := c.Write(make([]byte, 10)); !errors.Is(err, errLink) {
					t.Fatal(err)
				}
			}
			_ = c.Close()
			select {
			case <-m.gone:
			case <-time.After(5 * time.Second):
				t.Fatal("the stuck supervisor stays")
			}
		})
	}
}

func TestAnEndFromBothSidesNeedsNoSecondAnswer(t *testing.T) {
	t.Parallel()
	here, peer := net.Pipe()
	defer peer.Close()
	m := newMux(here, time.Minute)
	defer m.fail(errLink)
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	c, err := m.open("")
	if err != nil {
		t.Fatal(err)
	}
	s := c.(*stream)
	// The reader stops where it tells the session of its end; the session's owner closes it in that moment.
	s.mu.Lock()
	if err := put(peer, s.id, typeClose, []byte("done")); err != nil {
		t.Fatal(err)
	}
	known := func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.streams[s.id] != nil
	}
	for end := time.Now().Add(2 * time.Second); known() && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	waits := m.forget(s.id)
	s.mu.Unlock()
	if waits {
		t.Fatal("the mux waits for a second end of the session and would take the supervisor for stuck, with every script in it")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.closing) != 0 || m.err != nil {
		t.Fatal(len(m.closing), m.err)
	}
}

func TestGreeting(t *testing.T) {
	t.Parallel()
	answer := func(v any) func(net.Conn, muxFrame) bool {
		return func(peer net.Conn, f muxFrame) bool {
			if f.kind != typeData {
				return false
			}
			var b bytes.Buffer
			_ = writeFrame(&b, v)
			_ = put(peer, f.id, typeData, b.Bytes())
			return true
		}
	}
	for name, c := range map[string]struct {
		handle func(net.Conn, muxFrame) bool
		want   string
	}{
		"another version": {answer(message{Kind: kindDone, Err: &wireError{Text: "scripthost: internal failure: protocol version", Kinds: []string{"panic"}}}), "protocol 2, which every script needs"},
		"another error":   {answer(message{Kind: kindDone, Err: &wireError{Text: "x"}}), "did not answer as expected"},
		"a host call":     {answer(message{Kind: kindHost}), "did not answer as expected"},
		"dies": {func(peer net.Conn, f muxFrame) bool {
			_ = put(peer, f.id, typeClose, []byte("crash"))
			return true
		}, "did not answer as expected"},
		"garbage": {func(peer net.Conn, _ muxFrame) bool {
			_, _ = peer.Write([]byte("Usage: cat [FILE]..."))
			return true
		}, "did not answer as expected"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := poolOn(t, &fakeLink{handle: c.handle}, Options{}).Start(t.Context())
			if !errors.Is(err, scripthost.ErrUnavailable) || !strings.Contains(err.Error(), c.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestCloseEndsThePool(t *testing.T) {
	t.Parallel()
	l := &fakeLink{}
	p := NewPool(l, Options{})
	c := start(t, p)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, errLink) {
		t.Fatal(err)
	}
	if _, err := p.Start(t.Context()); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatal(err)
	}
	if l.count() != 1 {
		t.Fatalf("%d links after the end", l.count())
	}
}

func TestExitReasons(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]error{"memory": scripthost.ErrTooLarge, "busy": scripthost.ErrUnavailable, "failed": scripthost.ErrUnavailable, "crash": scripthost.ErrScript, "done": scripthost.ErrScript, "other": scripthost.ErrPanic} {
		t.Run(reason, func(t *testing.T) {
			l := &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
				if f.id == 1 || f.kind != typeData {
					return false
				}
				_ = put(peer, f.id, typeClose, []byte(reason))
				return true
			}}
			if _, err := New(poolOn(t, l, Options{})).Call(t.Context(), scripthost.Files{}, "index.ts", "x", nil, false, scripthost.Env{}); !errors.Is(err, want) {
				t.Fatal(err)
			}
		})
	}
}

// The runner is not trusted: a script that took it over talks to the server directly.
func TestAForgedRunnerGetsNothingMore(t *testing.T) {
	t.Parallel()
	raw := func(s string) []json.RawMessage { return []json.RawMessage{json.RawMessage(s)} }
	pay := message{Kind: kindHost, Module: "x", Fn: "pay"}
	for name, c := range map[string]struct {
		send    message
		times   int
		granted []string
		mutates bool
		calls   int
		want    string
	}{
		"allowed":          {pay, 1, []string{"pay"}, true, 1, ""},
		"no capability":    {pay, 1, nil, true, 0, "capability"},
		"not mutating":     {pay, 1, []string{"pay"}, false, 0, "mutates"},
		"unknown":          {message{Kind: kindHost, Module: "x", Fn: "nope"}, 1, []string{"*"}, true, 0, "notFound"},
		"unlisted JS":      {message{Kind: kindHost, Module: "x", Fn: "js"}, 1, []string{"*"}, true, 0, "notFound"},
		"too many":         {pay, 6, []string{"pay"}, true, 5, "tooLarge"},
		"large argument":   {message{Kind: kindHost, Module: "x", Fn: "pay", Args: raw(`"` + strings.Repeat("a", 2000) + `"`)}, 1, []string{"pay"}, true, 0, "tooLarge"},
		"large result":     {message{Kind: kindHost, Module: "x", Fn: "big"}, 1, []string{"*"}, true, 0, "tooLarge"},
		"checkpoint flood": {message{Kind: kindCheck, Name: "a"}, 6, nil, false, 0, "tooLarge"},
	} {
		t.Run(name, func(t *testing.T) {
			var last reply
			left := c.times
			l := &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
				if f.id == 1 || f.kind != typeData {
					return false
				}
				if left < c.times {
					_ = readFrame(bytes.NewReader(f.data), &last, MaxFrame)
				}
				next := c.send
				if left == 0 {
					next = message{Kind: kindDone}
				}
				left--
				var b bytes.Buffer
				_ = writeFrame(&b, next)
				_ = put(peer, f.id, typeData, b.Bytes())
				return true
			}}
			calls := 0
			env := scripthost.Env{
				Granted: c.granted, Limits: scripthost.Limits{MaxHostCalls: 5, MaxValueBytes: 1000},
				Modules: map[string]scripthost.Module{"x": {
					"pay": {Need: "pay", Mutates: true, Call: func(context.Context, []any) (any, error) { calls++; return 1, nil }},
					"big": {Call: func(context.Context, []any) (any, error) { return strings.Repeat("a", 2000), nil }},
					"js":  {JS: "() => 1"},
				}},
				Run: &scripthost.Run{Checkpoint: func(context.Context, scripthost.Checkpoint) (json.RawMessage, error) { return nil, nil }},
			}
			if _, err := New(poolOn(t, l, Options{})).Call(t.Context(), scripthost.Files{}, "index.ts", "x", nil, c.mutates, env); err != nil {
				t.Fatal(err)
			}
			if calls != c.calls {
				t.Fatalf("%d calls reached the host function, want %d", calls, c.calls)
			}
			if c.want == "" && last.Err != nil || c.want != "" && (last.Err == nil || len(last.Err.Kinds) == 0 || last.Err.Kinds[0] != c.want) {
				t.Fatalf("%+v", last.Err)
			}
		})
	}
}

func TestDescribeHasNoHost(t *testing.T) {
	t.Parallel()
	var last reply
	l := &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
		if f.id == 1 || f.kind != typeData {
			return false
		}
		next := message{Kind: kindDone}
		if readFrame(bytes.NewReader(f.data), &last, MaxFrame) == nil && last.Err == nil {
			next = message{Kind: kindHost, Module: "x", Fn: "f"}
		}
		var b bytes.Buffer
		_ = writeFrame(&b, next)
		_ = put(peer, f.id, typeData, b.Bytes())
		return true
	}}
	called := false
	env := scripthost.Env{Granted: []string{"*"}, Modules: map[string]scripthost.Module{"x": {"f": {Call: func(context.Context, []any) (any, error) { called = true; return 1, nil }}}}}
	if _, err := New(poolOn(t, l, Options{})).Describe(t.Context(), scripthost.Files{}, "index.ts", env); err != nil || called || last.Err == nil || last.Err.Kinds[0] != "describe" {
		t.Fatal(err, called, last.Err)
	}
}

func FuzzReadFrame(f *testing.F) {
	var b bytes.Buffer
	_ = writeFrame(&b, message{Kind: kindHost, Module: "x", Fn: "y", Args: []json.RawMessage{json.RawMessage("1")}})
	f.Add(b.Bytes())
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0, 2, '{', '}'})
	f.Fuzz(func(_ *testing.T, data []byte) {
		var m message
		if readFrame(bytes.NewReader(data), &m, MaxFrame) != nil {
			return
		}
		s := &session{lim: scripthost.DefaultLimits(), op: opCall}
		_, _ = s.answer(context.Background(), m)
		_ = s.result(m.Err)
		_ = cleanProblems(m.Problems)
	})
}

func FuzzReadMuxFrame(f *testing.F) {
	var b bytes.Buffer
	_ = put(&b, 7, typeData, []byte("hello"))
	_ = put(&b, 7, typeClose, []byte("done"))
	f.Add(b.Bytes())
	f.Add([]byte{0, 0, 0, 1, 1, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0, 1, 9, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bufio.NewReader(bytes.NewReader(in))
		for {
			_, kind, data, err := readMuxFrame(r)
			if err != nil {
				return
			}
			if kind > typeClose || len(data) > maxData {
				t.Fatalf("kind %d, %d bytes", kind, len(data))
			}
		}
	})
}
