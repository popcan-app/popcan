package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/workspace"
)

func TestAResetWaitsForTheTunnel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	fill(t, d.a.Config.DataDir, []string{"popcan.db"})
	at := "http://192.0.2.10:8080"
	owner := d.setUp(at, nil).Cookies()[0]
	if err := d.a.Store.Q.TunnelAdd(t.Context(), db.TunnelAddParams{Account: "a", Zone: "z", ZoneName: "example.com", Name: "n", Panel: "panel.example.com", TokenSecret: "s"}); err != nil {
		t.Fatal(err)
	}
	reset := func() (int, string) {
		res := d.ask(http.MethodPost, at+"/api/v1/system/reset", `{"confirm":"reset"}`, map[string]string{"X-Popcan": "1"}, owner)
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := reset(); code != http.StatusConflict || !strings.Contains(body, `"code":"tunnel"`) || !d.a.tunnel.On(t.Context()) {
		t.Fatalf("%d %s", code, body)
	}
	if err := d.a.Store.Q.TunnelDrop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if code, body := reset(); code >= 300 {
		t.Fatalf("%d %s", code, body)
	}
}

// oldApps are gone after the second try.
type oldApps struct{ tries atomic.Int32 }

func (o *oldApps) Here() bool { return true }

func (o *oldApps) Erase(context.Context) error {
	if o.tries.Add(1) < 2 {
		return errors.New("busy")
	}
	return nil
}

func TestAResetErasesTheServerApps(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	fill(t, d.a.Config.DataDir, []string{"popcan.db"})
	at := "http://192.0.2.10:8080"
	owner := d.setUp(at, nil).Cookies()[0]
	e, old := d.a.serverSide.engine, &oldApps{}
	wish := func() string {
		b, _ := os.ReadFile(filepath.Join(wishesDir(d.a.Config), "apps"))
		return string(b)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no end of waiting for ", what)
			}
		}
	}
	serve := func() (stop func()) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); e.run(ctx) }()
		return func() { cancel(); <-done }
	}
	marked := func() bool { _, err := os.Stat(e.eraseFile()); return err == nil }
	stop := serve()
	if err := e.reset(); err != nil || marked() {
		t.Fatal("a server that never had apps waits for their end", err)
	}
	d.turn(t, "true")
	until("the engine", func() bool { return wish() == "on\n" && e.runtime() != nil })

	var works atomic.Bool
	others, end := context.WithCancel(t.Context())
	defer end()
	go d.a.whileServerApps(others, func(ctx context.Context) { works.Store(true); <-ctx.Done(); works.Store(false) })
	until("the other parts", works.Load)

	sk := d.a.Agents.Skills
	if _, err := sk.PutServerFiles(t.Context(), "diary", map[string]string{workspace.ComposeFile: "services: {}\n"}, map[string]skills.ServerOwnPut{"secret.conf": {Data: "mine"}}, "Owner"); err != nil {
		t.Fatal(err)
	}

	away := errors.New("no engine")
	e.mu.Lock()
	e.open = func(context.Context) (appsEraser, error) { return nil, away }
	e.mu.Unlock()
	res := d.ask(http.MethodPost, at+"/api/v1/system/reset", `{"confirm":"reset"}`, map[string]string{"X-Popcan": "1"}, owner)
	if res.StatusCode >= 300 {
		t.Fatal(res.StatusCode)
	}
	if e.runtime() != nil || !marked() {
		t.Fatal("the apps of the former owner can be used")
	}
	if own, err := sk.ServerOwn("diary", ""); len(own) > 0 || err != nil && !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("the next owner's app begins with files of the former one", own, err)
	}
	until("the other parts to end", func() bool { return !works.Load() })
	stop()
	e.open = func(context.Context) (appsEraser, error) { return old, nil }
	stop = serve()
	defer stop()
	until("the apps to go", func() bool { return !marked() && wish() == "off\n" })
	if n := old.tries.Load(); n != 2 {
		t.Error(n)
	}
	d.turn(t, "true")
	until("the engine for the next owner", func() bool { return wish() == "on\n" && e.runtime() != nil })
}
