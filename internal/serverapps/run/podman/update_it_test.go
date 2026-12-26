//go:build it && linux

package podman

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
)

// opened is a runtime whose copies go through the door into a vault.
type opened struct {
	ran
	v *vault
}

func (o opened) Save(ctx context.Context, app string, placement int64, _ run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	r, err := o.v.door.Open(copies.Here, o.v.at, true)
	if err != nil {
		return run.Saved{}, err
	}
	defer r.Close()
	return o.Runtime.Save(ctx, app, placement, run.Vault{Run: r.ID(), Password: someKey, Tags: []string{"it"}, At: time.Now()}, said)
}

func (o opened) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	r, err := o.v.door.Open(copies.Here, o.v.at, false)
	if err != nil {
		return err
	}
	defer r.Close()
	return o.Runtime.Bring(ctx, app, placement, job, run.Vault{Run: r.ID(), Password: someKey, Tags: []string{"it"}, At: time.Now(), Snapshot: v.Snapshot}, said)
}

const updated = `name: one
services:
  web:
    image: %s
    entrypoint: ["sh", "-c", "if command -v psql; then echo new >/data/x; test -f /data/fits || exit 1; else test -f /data/x || echo old >/data/x; fi; sleep 1000"]
    volumes: ["./data:/data"]
    deploy: {resources: {limits: {memory: 256M}}}
x-popcan:
  version: 1
`

func TestITServerAppsUpdateAndGoBack(t *testing.T) {
	b := itRuntime(t)
	v := b.vault(t)
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	copier := &serverappstest.Copier{}
	m := serverapps.New(serverapps.Options{
		Store: st, Runtimes: serverappstest.Runtimes{"": opened{ran{b.Runtime}, v}}, Secrets: memory.New(), Digests: &serverappstest.Digests{}, Files: &serverappstest.Files{},
		On: func(context.Context) bool { return true }, Room: func(context.Context, string) serverapps.ServerAppRoom { return serverapps.ServerAppRoom{} },
		Tell: func(context.Context, serverapps.Notice) {}, Now: time.Now, Log: slog.Default(), Copier: copier,
	})
	life, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(life) }()
	t.Cleanup(func() { stop(); <-done })
	owner := serverapps.By{Key: "owner", Owner: true}
	ended := func(j serverapps.ServerJob) serverapps.ServerJob {
		t.Helper()
		begin := time.Now()
		for j.Status == serverapps.JobRunning {
			if time.Since(begin) > 4*time.Minute {
				t.Fatalf("no end: %+v", j)
			}
			time.Sleep(200 * time.Millisecond)
			if j, err = m.Job(ctx, j.ID); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("%s: %s %s at %s in %s", j.Kind, j.Status, j.Code, j.Step, time.Since(begin).Round(time.Millisecond))
		return j
	}
	apply := func(i spec.Image) serverapps.ServerJob {
		t.Helper()
		c, err := m.PutDraft(ctx, "one", serverapps.ServerAppFiles{Compose: fmt.Sprintf(updated, i.Source+"@"+i.Digest)}, owner)
		if err != nil || c.Plan == nil {
			t.Fatalf("%+v %v", c, err)
		}
		a, err := m.Apply(ctx, "one", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
		if err != nil || a.Job == nil {
			t.Fatalf("%+v %v", a, err)
		}
		return ended(*a.Job)
	}
	is := func(what, text string) {
		t.Helper()
		b.until(t, "one", what, func(s run.AppState) bool { return s.State == run.Healthy })
		if got := b.ran(t, "one", "web", "cat /data/x"); got != text {
			t.Errorf("%s: the data are %q", what, got)
		}
		if left, _ := filepath.Glob(filepath.Join(b.c.Folders, "data/one.*")); len(left) != 0 {
			t.Errorf("%s: %v", what, left)
		}
	}
	if j := apply(busybox); j.Kind != serverapps.Install || j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	is("installed", "old")
	if j := apply(postgres); j.Kind != serverapps.Update || j.Status != serverapps.JobBack {
		t.Fatalf("%+v", j)
	}
	is("the old version after one that broke", "old")
	b.ran(t, "one", "web", "touch /data/fits")
	if j := apply(postgres); j.Kind != serverapps.Update || j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	is("the new version", "new")
	j, err := m.GoBack(ctx, "one", owner)
	if err != nil {
		t.Fatal(err)
	}
	if j = ended(j); j.Kind != serverapps.Downgrade || j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	is("gone back", "old")
}
