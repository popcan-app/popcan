//go:build it && linux

package podman

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// shop has a page program that does nothing in its old version and ruins the database in its new one.
const shop = `name: one
services:
  db:
    image: %s
    environment: {POSTGRES_PASSWORD: shop}
    volumes: ['rows:/var/lib/postgresql/data']
    healthcheck: {test: ["CMD-SHELL", "pg_isready -U postgres -h 127.0.0.1"], interval: 2s, retries: 60}
    deploy: {resources: {limits: {memory: 256M}}}
  web:
    image: %s
    environment: {PGPASSWORD: shop, PGHOST: db, PGUSER: postgres}
    entrypoint: ["sh", "-c", "if command -v psql; then until psql -c 'drop table rows'; do sleep 1; done; exit 1; fi; sleep 10000"]
    deploy: {resources: {limits: {memory: 64M}}}
volumes: {rows: {}}
x-popcan:
  version: 1
`

func TestITServerAppsCopyUpdateAndMove(t *testing.T) {
	here, far := itEngine(t, false), itEngine(t, true)
	v := here.vault(t)
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i, id := range []string{itHome, itAttic} {
		if err := st.Q.MachineAdd(ctx, db.MachineAddParams{ID: id, Name: id, PublicKey: id, Address: "10.77.0." + strconv.Itoa(i+1), Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: itHome, KeySecret: "key"}); err != nil {
		t.Fatal(err)
	}
	m := serverapps.New(serverapps.Options{
		Store: st, Runtimes: serverappstest.Runtimes{"": opened{ran{here.Runtime}, v}, itAttic: far.Runtime}, Secrets: memory.New(), Files: &serverappstest.Files{},
		Digests: &serverappstest.Digests{}, Copier: &serverappstest.Copier{}, Carry: itLine{"": here.Runtime, itAttic: far.Runtime},
		Machines: func(context.Context) ([]machines.AppMachine, error) {
			return []machines.AppMachine{{ID: itHome, Main: true, State: machines.Works}, {ID: itAttic, State: machines.Works}}, nil
		},
		On: func(context.Context) bool { return true },
		Room: func(context.Context, string) serverapps.ServerAppRoom {
			return serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 50 << 30}
		},
		Tell: func(context.Context, serverapps.Notice) {}, Now: time.Now, Log: slog.Default(),
	})
	life, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); m.Run(life) }()
	defer func() { stop(); <-over }()

	owner := serverapps.By{Key: "owner", Owner: true}
	ends := func(kind serverapps.JobKind, status serverapps.JobStatus, j serverapps.ServerJob, err error) {
		t.Helper()
		began := time.Now()
		for ; err == nil && j.Status == serverapps.JobRunning && time.Since(began) < 5*time.Minute; time.Sleep(100 * time.Millisecond) {
			j, err = m.Job(ctx, j.ID)
		}
		if err != nil || j.Kind != kind || j.Status != status {
			t.Fatalf("%+v %v\nhere:\n%s\nfar:\n%s", j, err, wrote(here, "one"), wrote(far, "one"))
		}
		t.Logf("%s ended as %s %s in %s", j.Kind, j.Status, j.Code, time.Since(began).Round(100*time.Millisecond))
	}
	apply := func(web spec.Image) (serverapps.ServerJob, error) {
		t.Helper()
		c, err := m.PutDraft(ctx, "one", serverapps.ServerAppFiles{Compose: fmt.Sprintf(shop, postgres.Source+"@"+postgres.Digest, web.Source+"@"+web.Digest)}, owner)
		if err != nil || c.Plan == nil {
			t.Fatalf("%+v %v", c, err)
		}
		a, err := m.Apply(ctx, "one", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
		if err != nil {
			return serverapps.ServerJob{}, err
		}
		return *a.Job, nil
	}
	psql := func(b *bench, q string) string {
		t.Helper()
		return b.ran(t, "one", "db", "psql -X -A -t -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -U postgres -c \""+q+"\"")
	}
	sound := func(b, off *bench, rows string) {
		t.Helper()
		b.until(t, "one", "well", func(s run.AppState) bool { return s.State == run.Healthy })
		if got := psql(b, "select string_agg(x, ',' order by x) from rows"); got != rows {
			t.Fatalf("the rows are %q, want %q", got, rows)
		}
		there, err := off.list(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for name, x := range there {
			if x.Labels[labelApp] == "one" && x.runs() {
				t.Fatalf("%s runs at the other side", name)
			}
		}
	}

	j, err := apply(busybox)
	ends(serverapps.Install, serverapps.JobDone, j, err)
	psql(here, "create table rows (x text); insert into rows values ('a')")
	j, err = m.Copy(ctx, "one", owner)
	ends(serverapps.Copy, serverapps.JobDone, j, err)
	psql(here, "insert into rows values ('b')")
	j, err = apply(postgres)
	ends(serverapps.Update, serverapps.JobBack, j, err)
	sound(here, far, "a,b")
	j, err = m.Move(ctx, "one", serverapps.ServerAppMove{Machine: itAttic}, owner)
	ends(serverapps.Move, serverapps.JobDone, j, err)
	sound(far, here, "a,b")
	psql(far, "insert into rows values ('c')")
	j, err = m.GoBack(ctx, "one", owner)
	ends(serverapps.Move, serverapps.JobDone, j, err)
	sound(here, far, "a,b,c")
	all, err := m.Copies(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all.Copies {
		if c.Trigger == serverapps.CopyByHand {
			j, err = m.Restore(ctx, "one", serverapps.ServerAppRestore{Copy: c.ID}, owner)
			ends(serverapps.Restore, serverapps.JobDone, j, err)
			sound(here, far, "a")
			return
		}
	}
	t.Fatalf("the copy made by hand is gone: %+v", all)
}
