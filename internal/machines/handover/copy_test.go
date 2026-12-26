package handover

import (
	"context"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestTheCopyComesOverSeveralConnections(t *testing.T) {
	t.Parallel()
	const job = "sjob_aaaaaaaaaaaaaaaa"
	from, to := t.TempDir(), t.TempDir()
	text := make([]byte, 3*pieceSize+12345)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(text)
	must(t, os.WriteFile(filepath.Join(from, "large"), text, 0o600))
	must(t, os.WriteFile(filepath.Join(from, "empty"), nil, 0o600))
	must(t, os.MkdirAll(filepath.Join(from, "small"), 0o700))
	must(t, os.WriteFile(filepath.Join(from, "small", "one"), []byte("one"), 0o600))

	var mu sync.Mutex
	at, most, cuts := 0, 0, 0
	together := make(chan struct{})
	give := newGiver(from, job, true).Handler()
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "large" {
			give.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		if at++; at > most {
			most = at
		}
		if at == 3 {
			select {
			case <-together:
			default:
				close(together)
			}
		}
		cut := cuts < 2
		cuts++
		mu.Unlock()
		defer func() {
			mu.Lock()
			at--
			mu.Unlock()
		}()
		select {
		case <-together:
		case <-time.After(2 * time.Second):
		}
		if cut {
			w = &short{w, 100_000}
		}
		give.ServeHTTP(w, r)
	})}
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	must(t, err)
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	s := &Successor{
		Data: to, Dir: filepath.Join(to, "machine"), Wishes: filepath.Join(to, "host"), Server: true, pause: time.Millisecond,
		Digest: func(context.Context) (string, error) { return digest, nil }, Addresses: func() wire.Addresses { return wire.Addresses{UDP: []string{}} },
		Look: func(context.Context, string) error { return nil },
	}
	must(t, s.Ground(t.Context(), wire.MainGrounds{Job: job, Digest: digest}))
	got, err := s.Fetch(t.Context(), func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
	}, wire.MainFetches{Job: job, Last: true}, func(devices.Fetched) {})
	if err != nil || got.Bytes != int64(len(text))+3 {
		t.Fatal(got, err)
	}
	for name, want := range map[string][]byte{"large": text, "empty": {}, "small/one": []byte("one")} {
		if b, err := os.ReadFile(filepath.Join(to, Coming, name)); err != nil || !slices.Equal(b, want) {
			t.Error(name, len(b), err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(to, Coming, partFile+"*")); len(left) > 0 {
		t.Error("left behind:", left)
	}
	if mu.Lock(); most < 3 {
		t.Error("connections at once:", most)
	}
	mu.Unlock()
}

// short is a line that is cut.
type short struct {
	http.ResponseWriter
	left int
}

func (s *short) Write(b []byte) (int, error) {
	if len(b) > s.left {
		_, _ = s.ResponseWriter.Write(b[:s.left])
		panic(http.ErrAbortHandler)
	}
	s.left -= len(b)
	return s.ResponseWriter.Write(b)
}

func TestAServerNobodyReachesIsFoundBeforeTheCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.hidden = true
	w.start()
	if got := w.moves(attic); got != "back address" {
		t.Error(got)
	}
	w.mu.Lock()
	if w.fetches != 0 {
		t.Error("copies before anybody asked for the panel:", w.fetches)
	}
	w.hidden = false
	w.mu.Unlock()
	arrives(t, w)
}

func TestTheEstimateIsThereBeforeTheFirstMove(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	w.until("two servers", func() bool {
		ok := false
		w.ask(func(_ *box, m *Mover) {
			s, err := m.State(w.ctx)
			ok = err == nil && len(s.Targets) == 2
			for _, x := range s.Targets {
				if ok && x.Seconds != x.Bytes*8/8_000_000+1 {
					t.Errorf("the first look says %+v", x)
				}
			}
		})
		return ok
	})
	w.ask(func(_ *box, m *Mover) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.speeds) != 2 {
			t.Error(m.speeds)
		}
	})
}
