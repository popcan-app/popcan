//go:build it && linux

package podman

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	itHome  = "m_aaaaaaaaaaaaaaaa"
	itAttic = "m_bbbbbbbbbbbbbbbb"
	itApp   = "ledger"
)

// ledger writes one row after another, and says ack only when PostgreSQL said that it is there. Beside
// that it says what it found when it began.
const ledger = `name: ledger
services:
  db:
    image: docker.io/library/postgres:17-alpine
    environment:
      POSTGRES_PASSWORD: ledger
      PGDATA: /data/pg
    volumes: ['rows:/data']
    healthcheck: {test: ["CMD-SHELL", "pg_isready -U postgres -h 127.0.0.1"], interval: 2s, retries: 60}
    deploy: {resources: {limits: {memory: 256M}}}
  writer:
    image: docker.io/library/postgres:17-alpine
    environment: {PGPASSWORD: ledger, PGHOST: db, PGUSER: postgres}
    volumes: ['films:/films']
    entrypoint: ["sh", "-c"]
    command:
      - |
        until psql -qc "create table if not exists rows (n bigint primary key, pad text)"; do sleep 1; done
        n=$$(psql -Atc "select coalesce(max(n), 0) from rows")
        found="$$n of $$(psql -Atc "select count(*) from rows")"
        echo "$$found" >>/films/begins
        while true; do
          n=$$((n + 1))
          psql -qc "insert into rows values ($$n, repeat('x', 2000))" || { echo "not $$n"; sleep 1; n=$$((n - 1)); continue; }
          echo "ack $$n found $$found"
        done
    deploy: {resources: {limits: {memory: 128M}}}
x-popcan:
  version: 1
volumes:
  rows: {}
  films: {x-popcan: {folder: Films}}
`

type fixedDigests string

func (d fixedDigests) Digest(context.Context, spec.Image) (string, error) { return string(d), nil }

// itLine copies between two engines without a tunnel.
type itLine map[string]*Runtime

type itCarrying struct {
	parts []*carry.Carrier
	about []carry.Part
}

func (c itCarrying) each(do func(i int, p *carry.Carrier) (carry.Report, error)) (all carry.Report, err error) {
	for i, p := range c.parts {
		if all, err = do(i, p); err != nil {
			return all, err
		}
	}
	return all, nil
}

func (c itCarrying) Sizes(ctx context.Context) (from, to carry.Size, err error) {
	for i, p := range slices.Backward(c.parts) {
		taken := to.Taken
		if from, to, err = p.Sizes(ctx); err != nil {
			return from, to, err
		}
		to.Taken = taken || c.about[i].Shared && to.Files > c.about[i].Made
	}
	return from, to, nil
}

func (c itCarrying) Warm(ctx context.Context) error {
	_, err := c.each(func(_ int, p *carry.Carrier) (carry.Report, error) { return carry.Report{}, p.Warm(ctx) })
	return err
}

func (c itCarrying) Last(ctx context.Context, since int64) (carry.Report, error) {
	return c.each(func(_ int, p *carry.Carrier) (carry.Report, error) { return p.Last(ctx, since) })
}

func (c itCarrying) Compare(ctx context.Context) (carry.Report, error) {
	return c.each(func(i int, p *carry.Carrier) (carry.Report, error) { return p.Compare(ctx, len(c.about[i].Deep) > 0) })
}

func (itCarrying) Moved() int64 { return 0 }
func (itCarrying) Close() error { return nil }

func (l itLine) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	out := itCarrying{about: j.Parts}
	for i, x := range j.Parts {
		to, err := l[j.To.Machine].StartCarry(ctx, j.App, j.To.Placement, run.Carry{Job: j.ID, Side: run.Take, Deep: x.Deep, Part: i})
		if err != nil {
			return nil, err
		}
		from, err := l[j.From.Machine].StartCarry(ctx, j.App, j.From.Placement, run.Carry{Job: j.ID, Side: run.Give, Deep: x.Deep, Part: i})
		if err != nil {
			return nil, err
		}
		out.parts = append(out.parts, &carry.Carrier{Streams: 2, Log: slog.Default(), To: carry.Dial(to), From: carry.Dial(from)})
	}
	return out, nil
}

func (l itLine) End(ctx context.Context, j carry.Job) error {
	var errs []error
	for i := range j.Parts {
		errs = append(errs,
			l[j.To.Machine].EndCarry(ctx, j.App, j.To.Placement, run.Carry{Job: j.ID, Side: run.Take, Part: i}),
			l[j.From.Machine].EndCarry(ctx, j.App, j.From.Placement, run.Carry{Job: j.ID, Side: run.Give, Part: i}))
	}
	return errors.Join(errs...)
}

func itEngine(t *testing.T, attic bool) *bench {
	t.Helper()
	image, id, _ := strings.Cut(os.Getenv("POPCAN_IT_APPS_IMAGE"), " ")
	if id == "" {
		t.Skip("scripts/it-apps.sh runs this")
	}
	c := Config{Dir: t.TempDir(), Cgroups: "/sys/fs/cgroup", Image: archive{id, image}}
	if attic {
		c.Run, c.Doors, c.Folders = "/run/popcan-attic", "/run/popcan-attic-doors", "/var/lib/popcan-apps/attic"
	}
	r, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{Runtime: r, where: r.c.Folders}
	b.clean(t)
	t.Cleanup(func() { b.clean(t) })
	b.watch(t)
	return b
}

// told answers the newest row the writer was told of, and what it found when it began.
func (b *bench) told(t *testing.T) (ack, found, of int64) {
	t.Helper()
	lines, err := b.Logs(t.Context(), itApp, "writer", time.Time{}, 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		_, _ = fmt.Sscanf(l.Text, "ack %d found %d of %d", &ack, &found, &of)
	}
	return ack, found, of
}

func TestITServerAppsMoveWhileTheyWrite(t *testing.T) {
	here, far := itEngine(t, false), itEngine(t, true)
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
		Store: st, Runtimes: serverappstest.Runtimes{"": here.Runtime, itAttic: far.Runtime}, Secrets: memory.New(), Files: &serverappstest.Files{},
		Digests: fixedDigests("sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325"),
		Carry:   itLine{"": here.Runtime, itAttic: far.Runtime},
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
	ended := make(chan struct{})
	go func() { defer close(ended); m.Run(life) }()
	defer func() { stop(); <-ended }()

	owner := serverapps.By{Key: "owner", Owner: true}
	wait := func(j serverapps.ServerJob, err error) {
		t.Helper()
		began, step := time.Now(), serverapps.Step("")
		for end := began.Add(5 * time.Minute); err == nil && j.Status == serverapps.JobRunning && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if j.Step != step {
				step = j.Step
				t.Logf("%s %s after %s", j.Kind, step, time.Since(began).Round(100*time.Millisecond))
			}
			j, err = m.Job(ctx, j.ID)
		}
		if err != nil || j.Status != serverapps.JobDone {
			t.Fatalf("%+v %v\nhere:\n%s\nfar:\n%s", j, err, wrote(here, itApp), wrote(far, itApp))
		}
		t.Logf("%s took %s", j.Kind, time.Since(began).Round(100*time.Millisecond))
	}
	c, err := m.PutDraft(ctx, itApp, serverapps.ServerAppFiles{Compose: ledger}, owner)
	if err != nil || c.Plan == nil {
		t.Fatalf("%+v %v", c, err)
	}
	a, err := m.Apply(ctx, itApp, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
	if err != nil {
		t.Fatal(err)
	}
	wait(*a.Job, nil)
	sharedOf := []string{DefaultFolders + "/shared/Films", "/var/lib/popcan-apps/attic/shared/Films"}
	sides, last := []*bench{here, far}, int64(0)
	for i, order := range []func() (serverapps.ServerJob, error){
		func() (serverapps.ServerJob, error) {
			return m.Move(ctx, itApp, serverapps.ServerAppMove{Machine: itAttic}, owner)
		},
		func() (serverapps.ServerJob, error) { return m.GoBack(ctx, itApp, owner) },
	} {
		from, to := sides[i], sides[1-i]
		from.until(t, itApp, "writing", func(run.AppState) bool { ack, _, _ := from.told(t); return ack > last+50 })
		wait(order())
		var found, of int64
		to.until(t, itApp, "reading", func(run.AppState) bool { _, found, of = to.told(t); return found > last })
		ack, _, _ := from.told(t)
		if found < ack || found != of || ack <= last {
			t.Fatalf("acknowledged %d, found %d of %d", ack, found, of)
		}
		t.Logf("acknowledged %d before the move, found %d, none missing", ack, of)
		last = found
		if b, err := os.ReadFile(sharedOf[1-i] + "/begins"); err != nil || strings.Count(string(b), "\n") != i+2 {
			t.Fatalf("the shared folder did not go along: %q %v", b, err)
		}
		for _, b := range sides {
			there, err := b.list(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for name, x := range there {
				if x.Labels[labelRole] == roleCarry || b == from && x.runs() {
					t.Fatalf("%s is left", name)
				}
			}
		}
	}
	wait(m.Remove(ctx, itApp, true, owner))
	for end := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
		rows, err := st.Q.WaysBackOf(ctx, "app:"+itApp)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%+v", rows)
		}
	}
	if _, err := os.Stat(sharedOf[1]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the shared folder stayed with the old side", err)
	}
	if _, err := os.Stat(sharedOf[0]); err != nil {
		t.Fatal("a removal took a shared folder", err)
	}
	for _, folder := range []string{DefaultFolders, "/var/lib/popcan-apps/attic"} {
		if _, err := os.Stat(folder + "/data/" + itApp); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(folder, err)
		}
	}
}

func wrote(b *bench, app string) string {
	lines, err := b.Logs(context.Background(), app, "", time.Time{}, 40)
	if err != nil {
		return err.Error()
	}
	var out strings.Builder
	for _, l := range slices.Clone(lines) {
		out.WriteString(l.Service + ": " + l.Text + "\n")
	}
	return out.String()
}
