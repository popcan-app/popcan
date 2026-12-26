package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
)

func TestAJobWaitsForAnEngineThatWasJustTurnedOn(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	a := d.a
	a.serverSide.retry = 5 * time.Millisecond
	dir := t.TempDir()
	memory := filepath.Join(dir, "memory")
	rt, err := podman.New(podman.Config{Dir: dir, Memory: memory})
	if err != nil {
		t.Fatal(err)
	}
	e := a.serverSide.engine
	ask := func(ctx context.Context) <-chan error {
		out := make(chan error, 1)
		go func() {
			_, err := e.Apps(ctx, "")
			out <- err
		}()
		return out
	}
	if err := <-ask(t.Context()); !errors.Is(err, serverapps.ErrUnavailable) || e.starting(t.Context()) {
		t.Fatal("while the part is off", err)
	}
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	job := ask(t.Context())
	e.mu.Lock()
	e.rt = rt
	e.mu.Unlock()
	select {
	case err := <-job:
		t.Fatal("the job did not wait:", err)
	case <-time.After(50 * time.Millisecond):
	}
	if at, err := a.appsNow(t.Context()); err != nil || !at.Starting {
		t.Fatal("an engine that has not answered yet is not said to start", err)
	}
	if err := os.WriteFile(memory, []byte("memory=1000"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-job; err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(memory); err != nil {
		t.Fatal(err)
	}
	if e.starting(t.Context()) {
		t.Fatal("an engine that answered once starts for ever")
	}
	waits := ask(t.Context())
	e.mu.Lock()
	e.comes = time.Now()
	e.mu.Unlock()
	if err := <-waits; err != nil {
		t.Fatal("it waits for ever", err)
	}
	e.mu.Lock()
	e.began = time.Now().Add(-startsWithin)
	e.mu.Unlock()
	if e.starting(t.Context()) {
		t.Fatal("an engine that never comes starts for ever")
	}
}

func TestTheOwnerReadsWhatToDoAboutFewLocks(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	d.a.serverSide.engine.tell(t.Context(), podman.Event{Code: podman.LocksLow, App: "photos"})
	d.a.serverSide.engine.tell(t.Context(), podman.Event{Code: podman.DiskFull})
	all, _, err := d.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 10)
	if err != nil || len(all) != 1 || !strings.Contains(all[0].Body, "together with their data") || !strings.Contains(all[0].Body, "photos") {
		t.Fatalf("%v %+v", err, all)
	}
}
