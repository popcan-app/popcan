package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func buildWithSkills(t *testing.T) *App {
	t.Helper()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger(), WithScripts(runnertest.New(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	waitSkills(t, a)
	return a
}

func waitSkills(t *testing.T, a *App) {
	t.Helper()
	select {
	case <-a.skillsRead:
	case <-time.After(time.Minute):
		t.Fatal("the skills were not read")
	}
}

// awayEngine describes nothing until it is let back, and then works.
type awayEngine struct {
	scripthost.Engine
	back  atomic.Bool
	hang  bool
	asked chan struct{}
	once  sync.Once
}

func (e *awayEngine) Describe(ctx context.Context, f scripthost.Files, entry string, env scripthost.Env) (scripthost.Description, error) {
	e.once.Do(func() { close(e.asked) })
	if e.back.Load() {
		return e.Engine.Describe(ctx, f, entry, env)
	}
	if e.hang {
		<-ctx.Done()
	}
	return scripthost.Description{}, scripthost.ErrUnavailable
}

func TestStartDoesNotWaitForScripts(t *testing.T) {
	t.Parallel()
	for _, hang := range []bool{false, true} {
		e := &awayEngine{Engine: runnertest.New(t), hang: hang, asked: make(chan struct{})}
		a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger(), WithScripts(e))
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-e.asked:
		case <-time.After(time.Minute):
			t.Fatal("the skills are never read")
		}
		if l, err := a.Agents.Skills.List(t.Context()); err != nil || len(l) != 0 {
			t.Errorf("%d skills before scripts work: %v", len(l), err)
		}
		if !hang {
			e.back.Store(true)
			waitSkills(t, a)
			if l, err := a.Agents.Skills.List(t.Context()); err != nil || len(l) != 2 {
				t.Errorf("%d skills after scripts came back: %v", len(l), err)
			}
		}
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}
}

func TestOnlyTheServerStartsAScriptContainer(t *testing.T) {
	t.Parallel()
	sock, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sock) })
	sock = filepath.Join(sock, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan string, 1)
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if all := r.URL.String() + string(b); strings.Contains(all, "popcan-app%2Fagents") || strings.Contains(all, "popcan-app/agents") || strings.Contains(all, "app.popcan.runner") {
			select {
			case asked <- r.Method + " " + r.URL.Path:
			default:
			}
		}
		if r.URL.Path == "/version" {
			_, _ = io.WriteString(w, `{"ApiVersion":"1.47","MinAPIVersion":"1.24"}`)
			return
		}
		http.Error(w, `{"message":"no"}`, http.StatusInternalServerError)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	dir := t.TempDir()
	cfg, db := config.Config{DataDir: dir, Listen: ":0"}, storetest.In(t, dir)
	start := func(opts ...Option) *App {
		a, err := Build(t.Context(), cfg, db, store.NopLogger(), opts...)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := start()
	if err := a.Settings.Set(t.Context(), "docker.socket", sock); err != nil {
		t.Fatal(err)
	}
	_ = a.Close()

	a = start()
	if a.skillsRead != nil {
		t.Error("a command that serves nothing reads skills")
	}
	if _, err := a.Agents.Skills.Save(t.Context(), "demo", scripthost.Files{"index.ts": "export const a = 1"}, "x", "Owner"); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Errorf("save without an engine: %v", err)
	}
	_ = a.Close()
	select {
	case r := <-asked:
		t.Fatalf("a command that serves nothing asked Docker: %s", r)
	default:
	}

	a = start(WithScriptContainer(""))
	select {
	case <-asked:
	case <-time.After(time.Minute):
		t.Error("the server never asked Docker for its script container")
	}
	_ = a.Close()
}
