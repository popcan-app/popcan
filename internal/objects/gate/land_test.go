package gate_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/gate"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

var allYes = objects.Can{
	ListBuckets: objects.Yes, MakeBuckets: objects.Yes, IfNoneMatch: objects.Yes, IfMatch: objects.Yes,
	Parts: objects.Yes, CopyParts: objects.Yes, Tags: objects.Yes, RefusesHalf: objects.Yes,
}

const host = "popcan.internal:9000"

// land is a gate over storages that are reached by HTTP. Its table is that of objectstest.
type land struct {
	*objectstest.World
	gate  objects.Gate
	mu    sync.Mutex
	at    map[string]string
	calls map[string]*s3.Caller
	dials int
	out   io.Writer
}

func newLand(t testing.TB) *land {
	t.Helper()
	l := &land{World: objectstest.NewWorld(), at: map[string]string{}, calls: map[string]*s3.Caller{}, out: t.Output()}
	l.gate = gate.New(gate.Options{Table: l, Storages: l, Dialer: l, Clients: l, Log: slog.New(slog.NewTextHandler(t.Output(), nil))})
	return l
}

func (l *land) Dial(ctx context.Context, storage string) (net.Conn, error) {
	l.mu.Lock()
	at := l.at[storage]
	l.dials++
	l.mu.Unlock()
	return (&net.Dialer{}).DialContext(ctx, "tcp", at)
}

func (l *land) Client(_ context.Context, storage string) (objects.Client, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c := l.calls[storage]; c != nil {
		return c, nil
	}
	return nil, objects.ErrNotFound
}

// add puts a storage in that answers at address, one with a scheme as an outside storage.
func (l *land) add(id, address string, can objects.Can) *s3.Caller {
	s := objects.Storage{ID: id, Kind: objects.Own, AccessKey: "root", Secret: objects.NewSecret("root-secret"), Can: can}
	if _, at, ok := strings.Cut(address, "://"); ok {
		s.Kind, s.Address, address = objects.Outside, address, at
	}
	l.Add(s)
	c := s3.Open(s3.Options{Log: slog.New(slog.NewTextHandler(l.out, &slog.HandlerOptions{Level: slog.LevelDebug})), Address: s.Address, Key: s.AccessKey, Secret: s.Secret, Dial: func(ctx context.Context) (net.Conn, error) { return l.Dial(ctx, id) }})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at[id], l.calls[id] = address, c
	return c
}

// bucket makes one at a storage, with another name there.
func (l *land) bucket(t testing.TB, name, storage string) objects.Bucket {
	t.Helper()
	b := objects.Bucket{Name: name, At: objects.Side{Storage: storage, Bucket: "real-" + name, Gen: 1}}
	must(t, l.calls[storage].MakeBucket(t.Context(), b.At.Bucket))
	l.Set(b)
	return b
}

func (l *land) switchTo(ctx context.Context, bucket, storage string, held objects.Held) error {
	b, _ := l.Bucket(bucket)
	return held.Switch(ctx, func(ctx context.Context) error {
		return l.Switch(ctx, bucket, b.At, objects.Side{Storage: storage, Bucket: b.At.Bucket}, func(*sql.Tx) error { return nil })
	})
}

func (l *land) key(t testing.TB, id, app string, rights ...objects.Right) objects.Key {
	t.Helper()
	k, err := l.Give(t.Context(), objects.Key{ID: id, Secret: objects.NewSecret("secret of " + id + "+/="), Kind: objects.KeyApp, App: app, Rights: rights})
	must(t, err)
	return k
}

func all(buckets ...string) []objects.Right {
	out := []objects.Right{}
	for _, b := range buckets {
		out = append(out, objects.Right{Bucket: b, Write: true})
	}
	return out
}

// serve listens for one app.
func (l *land) serve(t testing.TB, from objects.From) string {
	t.Helper()
	return l.serveWith(t, from, func(*http.Request) {})
}

func (l *land) serveWith(t testing.TB, from objects.From, before func(r *http.Request)) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	at := srv.Listener.Addr().String()
	from.Hosts = append(from.Hosts, host, at)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		before(r)
		l.gate.Serve(from, w, r)
	})
	srv.Config.ReadHeaderTimeout = time.Minute
	srv.Start()
	t.Cleanup(srv.Close)
	return at
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func want(t testing.TB, err, is error) {
	t.Helper()
	if !errors.Is(err, is) {
		t.Fatalf("got %v, want %v", err, is)
	}
}

// versity starts the pinned versitygw over an empty folder.
func versity(t testing.TB, more ...string) (address, root string) {
	t.Helper()
	bin, err := exec.LookPath("versitygw")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("versitygw is not installed")
		}
		t.Skip("versitygw is not installed")
	}
	root = t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	address = ln.Addr().String()
	must(t, ln.Close())
	cmd := exec.Command(bin, append(append([]string{"--quiet", "--region", objects.Region, "--port", address, "posix"}, more...), root)...)
	cmd.Env = append(slices.Clone(os.Environ()), "ROOT_ACCESS_KEY=root", "ROOT_SECRET_KEY=root-secret")
	var said strings.Builder
	cmd.Stdout, cmd.Stderr = &said, &said
	must(t, cmd.Start())
	over := make(chan struct{})
	go func() { _ = cmd.Wait(); close(over) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-over })
	for range 200 {
		c, err := net.Dial("tcp", address)
		if err == nil {
			_ = c.Close()
			return address, root
		}
		select {
		case <-over:
			t.Fatal("versitygw ended: " + said.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatal("versitygw does not answer")
	return "", ""
}
