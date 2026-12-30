//go:build it && linux

package podman

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/objects/gate"
	hidden "github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
)

// later is the gate, which stands on a desk that stands on the engine.
type later struct{ to atomic.Pointer[gate.Inward] }

func (l *later) Take(ctx context.Context, app, service string, c net.Conn) {
	if to := l.to.Load(); to != nil {
		to.Take(ctx, app, service, c)
		return
	}
	_ = c.Close()
}

// allowed is the target of a request whose signature stands in the address.
func allowed(v objects.Values, method, path string) string {
	now := time.Now().UTC()
	s := s3.NewSigner(v.Secret.Open(), now.Format(s3.Day), v.Region)
	q := url.Values{
		"X-Amz-Algorithm": {s3.Algorithm}, "X-Amz-Credential": {v.Key + "/" + s.Scope}, "X-Amz-Date": {now.Format(s3.Stamp)}, "X-Amz-Expires": {"3600"}, "X-Amz-SignedHeaders": {"host"},
	}
	a := s3.Asked{Method: method, Path: path, Query: s3.Query(q), Signed: []string{"host"}, Headers: []string{v.Host + ":" + v.Port}, Payload: "UNSIGNED-PAYLOAD"}
	q.Set("X-Amz-Signature", s.Sign(s3.Algorithm, now.Format(s3.Stamp), a.Sum()))
	return path + "?" + s3.Query(q)
}

// TestITServerAppsWriteThroughTheGate has no part that is made up: an app in its container, its pipe, the gate, the pipe of
// the storage and the storage in another container.
func TestITServerAppsWriteThroughTheGate(t *testing.T) {
	to := &later{}
	b, _ := inwards(t, objects.Inwards{spec.WayStorage: to})
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(t.Output(), nil))
	d := desk.New(desk.Options{
		Store: st, Secrets: memory.New(), Runtimes: oneEngine{b.Runtime}, Log: log,
		Client: func(s objects.Storage, dial func(context.Context) (net.Conn, error)) objects.Client {
			return s3.New(s3.Options{Address: s.Address, Region: s.Region, Key: s.AccessKey, Secret: s.Secret, Dial: dial})
		},
		Dial: func(ctx context.Context, _, app, service string, port int) (net.Conn, error) {
			return b.Dial(ctx, app, service, port)
		},
	})
	in := gate.NewInward(gate.New(gate.Options{Table: d, Storages: d, Dialer: d, Clients: d, Log: log}), func() []string { return []string{"popcan.internal:9000"} }, log)
	defer in.Close()
	to.to.Store(in)
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); d.Run(ctx) }()
	defer func() { stop(); <-ended }()

	card, err := d.Add(t.Context(), objects.StorageAdd{Name: "Home", Usual: true})
	must(err)
	home := hidden.App(card.ID)
	t.Cleanup(func() { _ = b.Remove(context.Background(), home, b.record(home).Placement, true) })
	for end := time.Now().Add(10 * time.Minute); card.State != objects.Works; time.Sleep(300 * time.Millisecond) {
		if card, err = d.Card(t.Context(), card.ID); err != nil || time.Now().After(end) || card.Making != nil && card.Making.Status == "failed" {
			t.Fatalf("%+v %+v %v", card, card.Making, err)
		}
	}
	want := []spec.Storage{{Name: "files", Ask: "Pictures", Use: true}}
	v, err := d.ForApps().Give(t.Context(), "one", want, "")
	must(err)
	other, err := d.ForApps().Give(t.Context(), "two", want, "")
	must(err)
	path := "/" + v.Buckets["files"] + "/2026/a.txt"
	put := func(v objects.Values) string {
		return fmt.Sprintf(`printf 'PUT %%s HTTP/1.1\r\nHost: popcan.internal:9000\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello' '%s' | nc -w 20 popcan.internal 9000 | head -n 1; `, allowed(v, "PUT", path))
	}
	get := fmt.Sprintf(`echo "back: $(wget -q -T 20 -O - 'http://popcan.internal:9000%s')"; `, allowed(v, "GET", path))
	must(b.start(t, b.shell("one", put(other)+"echo; "+put(v)+get+"echo end; sleep 1000", stores)))
	said := b.saying(t, "one", "end\n")
	if !strings.Contains(said, " 403 ") || !strings.Contains(said, " 200 ") || !strings.Contains(said, "back: hello\n") {
		t.Fatal(said)
	}
	files := filepath.Join(DefaultFolders, "data", home)
	if in := holding(t, files, []byte("hello")); len(in) != 1 || !strings.HasSuffix(in[0], "/2026/a.txt") {
		t.Fatal("the file is not in the storage", in)
	}
	must(errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, true)))
	must(d.ForApps().End(t.Context(), "one", true))
	must(d.ForApps().End(t.Context(), "two", true))
	if in := holding(t, files, []byte("hello")); len(in) != 0 {
		t.Fatal("the file outlives its app", in)
	}
	must(d.RemoveStorage(t.Context(), card.ID))
	if _, err := os.Stat(files); !errors.Is(err, os.ErrNotExist) {
		t.Error("the storage left its folder", err)
	}
}
