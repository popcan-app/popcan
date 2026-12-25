package runner

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func frameOf(t *testing.T, v any) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := writeFrame(&b, v); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func rawFrame(body string) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...)
}

// forge answers the request of every session but the greeting with out, whatever the server says later.
func forge(out []byte) *fakeLink {
	seen := map[uint32]bool{}
	return &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
		if f.id == 1 || f.kind != typeData {
			return false
		}
		if seen[f.id] {
			return true
		}
		seen[f.id] = true
		for at := 0; at < len(out); at += maxData {
			if put(peer, f.id, typeData, out[at:min(at+maxData, len(out))]) != nil {
				return true
			}
		}
		return true
	}}
}

func TestNothingSentAheadRunsAfterTheTimeLimit(t *testing.T) {
	t.Parallel()
	for name, m := range map[string]message{"host calls": {Kind: kindHost, Module: "x", Fn: "pay"}, "notes": {Kind: kindStep, Label: "a"}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var ran atomic.Int32
				wait := func(ctx context.Context) {
					ran.Add(1)
					select {
					case <-ctx.Done():
					case <-time.After(100 * time.Millisecond):
					}
				}
				env := scripthost.Env{
					Limits: scripthost.Limits{Timeout: 50 * time.Millisecond},
					Modules: map[string]scripthost.Module{"x": {"pay": {Call: func(ctx context.Context, _ []any) (any, error) {
						wait(ctx)
						return 1, nil
					}}}},
					Step: func(string) { wait(context.Background()) },
				}
				h := New(poolOn(t, forge(bytes.Repeat(frameOf(t, m), 20)), Options{}))
				if _, err := h.Call(t.Context(), scripthost.Files{}, "index.ts", "x", nil, true, env); !errors.Is(err, scripthost.ErrTimeout) {
					t.Fatal(err)
				}
				if n := ran.Load(); n != 1 {
					t.Fatalf("%d ran", n)
				}
			})
		})
	}
}

func TestFramesAfterTheAnswerDoNothing(t *testing.T) {
	t.Parallel()
	calls := 0
	env := scripthost.Env{Modules: map[string]scripthost.Module{"x": {"pay": {Call: func(context.Context, []any) (any, error) { calls++; return 1, nil }}}}}
	h := New(poolOn(t, forge(append(frameOf(t, message{Kind: kindDone, Value: json.RawMessage("7")}), bytes.Repeat(frameOf(t, message{Kind: kindHost, Module: "x", Fn: "pay"}), 5)...)), Options{}))
	if out, err := h.Call(t.Context(), scripthost.Files{}, "index.ts", "x", nil, true, env); err != nil || string(out) != "7" || calls != 0 {
		t.Fatal(string(out), err, calls)
	}
}

func TestAForgedErrorIndexNamesNothing(t *testing.T) {
	t.Parallel()
	for _, i := range []int{-1, 1, 1 << 40} {
		h := New(poolOn(t, forge(frameOf(t, message{Kind: kindDone, Err: &wireError{Text: "x", Host: i}})), Options{}))
		if _, err := h.Call(t.Context(), scripthost.Files{}, "index.ts", "x", nil, true, scripthost.Env{}); !errors.Is(err, scripthost.ErrScript) {
			t.Fatal(i, err)
		}
	}
}

func TestRefusedCallsAreNotCollected(t *testing.T) {
	t.Parallel()
	s := &session{lim: scripthost.Limits{MaxHostCalls: 5, MaxValueBytes: 10}, op: opCall}
	for range 100 {
		r, _ := s.answer(t.Context(), message{Kind: kindHost, Module: "x", Fn: "nope"})
		if r.Err == nil || len(r.Err.Kinds) != 1 || r.Err.Kinds[0] != "notFound" {
			t.Fatalf("%+v", r.Err)
		}
	}
	if len(s.errs) > 5 {
		t.Fatalf("%d errors are kept", len(s.errs))
	}
}

func TestListsOfEmptyItemsAreCut(t *testing.T) {
	for _, c := range []string{
		`{"kind":"host","module":"x","fn":"f","args":[%]}`, `{"kind":"done","functions":[%]}`, `{"kind":"done","outcomes":[%]}`, `{"kind":"done","problems":[%]}`,
		`{"kind":"done","checks":[%]}`, `{"kind":"done","err":{"compile":{"problems":[%]}}}`,
	} {
		in := rawFrame(strings.Replace(c, "%", strings.Repeat("{},", 1_000_000)+"{}", 1))
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var m message
		err := readFrame(bytes.NewReader(in), &m, MaxFrame)
		runtime.ReadMemStats(&after)
		if !errors.Is(err, scripthost.ErrTooLarge) {
			t.Errorf("%s: %v", c, err)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 10*uint64(len(in)) {
			t.Errorf("%s: %d bytes for a frame of %d", c, n, len(in))
		}
	}
}

func TestADescriptionHasASize(t *testing.T) {
	t.Parallel()
	h := New(poolOn(t, forge(frameOf(t, message{Kind: kindDone, Meta: json.RawMessage(`"` + strings.Repeat("a", 5<<20) + `"`)})), Options{}))
	if _, err := h.Describe(t.Context(), scripthost.Files{}, "index.ts", scripthost.Env{}); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatal(err)
	}
}

func TestASessionTheServerDidNotOpen(t *testing.T) {
	t.Parallel()
	l := &fakeLink{}
	p := poolOn(t, l, Options{})
	c := start(t, p)
	defer c.Close()
	peer := l.last()
	for _, f := range []muxFrame{{99, typeOpen, nil}, {99, typeData, frameOf(t, message{Kind: kindHost})}, {99, typeClose, []byte("x")}} {
		if err := put(peer, f.id, f.kind, f.data); err != nil {
			t.Fatal(err)
		}
	}
	echo(t, c, "fine")
	m := c.(*stream).m
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.streams) != 1 || len(m.closing) != 0 {
		t.Fatal(len(m.streams), len(m.closing))
	}
}

func TestAStreamNobodyReadsHoldsNobody(t *testing.T) {
	t.Parallel()
	var slowID uint32
	full := make(chan struct{})
	p := poolOn(t, &fakeLink{handle: func(peer net.Conn, f muxFrame) bool {
		if f.id == 1 || f.kind != typeData {
			return false
		}
		n := 2
		if slowID == 0 {
			slowID, n = f.id, maxBuffered/maxData
			defer close(full)
		}
		for range n {
			if put(peer, f.id, typeData, make([]byte, maxData)) != nil {
				break
			}
		}
		return true
	}}, Options{})
	slow := start(t, p)
	defer slow.Close()
	if _, err := io.WriteString(slow, "x"); err != nil {
		t.Fatal(err)
	}
	// This peer reads nothing while it writes, so nothing else is sent before the buffer is full.
	<-full
	for range 3 {
		c := start(t, p)
		if _, err := io.WriteString(c, "x"); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(c, make([]byte, maxData)); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("a closed session still gives data")
		}
	}
	if n, err := io.CopyN(io.Discard, slow, maxBuffered); err != nil {
		t.Fatal(n, err)
	}
}

type slowClose struct {
	Link
	closed *atomic.Bool
}

type slowConn struct {
	io.ReadWriteCloser
	closed *atomic.Bool
}

func (l slowClose) Dial(ctx context.Context) (io.ReadWriteCloser, error) {
	c, err := l.Link.Dial(ctx)
	return slowConn{c, l.closed}, err
}

func (c slowConn) Close() error {
	err := c.ReadWriteCloser.Close()
	time.Sleep(100 * time.Millisecond)
	c.closed.Store(true)
	return err
}

func TestCloseWaitsForASupervisorThatIsStarting(t *testing.T) {
	t.Parallel()
	for range 10 {
		greeted, gone := make(chan struct{}), &atomic.Bool{}
		l := &fakeLink{handle: func(_ net.Conn, f muxFrame) bool {
			if f.kind == typeData {
				close(greeted)
			}
			return true
		}}
		p := NewPool(slowClose{l, gone}, Options{})
		go func() { _, _ = p.Start(context.Background()) }()
		<-greeted
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		if !gone.Load() {
			t.Fatal("the pool is closed and its container is not")
		}
	}
}

func TestIdleEndTakesNoNewSession(t *testing.T) {
	t.Parallel()
	p := poolOn(t, &fakeLink{}, Options{})
	c := start(t, p)
	defer c.Close()
	c.(*stream).m.rest()
	echo(t, c, "still here")
}
