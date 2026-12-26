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

// ledger writes one row after another, and says ack only when PostgreSQL said that it is there. When it begins it says
// what it found.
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
    entrypoint: ["sh", "-c"]
    command:
      - |
        until psql -qc "create table if not exists rows (n bigint primary key, pad text)"; do sleep 1; done
        n=$$(psql -Atc "select coalesce(max(n), 0) from rows")
        echo "found $$n of $$(psql -Atc "select count(*) from rows")"
        while true; do
          n=$$((n + 1))
          psql -qc "insert into rows values ($$n, repeat('x', 2000))" || { echo "not $$n"; sleep 1; n=$$((n - 1)); continue; }
          echo "ack $$n"
        done
    deploy: {resources: {limits: {memory: 128M}}}
x-popcan:
  version: 1
volumes:
  rows: {}
`

type fixedDigests string

func (d fixedDigests) Digest(context.Context, spec.Image) (string, error) { return string(d), nil }

// itLine copies between two engines without a tunnel.
type itLine map[string]*Runtime

type itCarrying struct {
	*carry.Carrier
	deep bool
}

func (c itCarrying) Compare(ctx context.Context) (carry.Report, error) {
	return c.Carrier.Compare(ctx, c.deep)
}
func (itCarrying) Close() error { return nil }

func (l itLine) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	if len(j.Parts) != 1 {
		return nil, fmt.Errorf("%d parts", len(j.Parts))
	}
	c := &carry.Carrier{Streams: 2, Log: slog.Default()}
	to, err := l[j.To.Machine].StartCarry(ctx, j.App, j.To.Placement, run.Carry{Job: j.ID, Side: run.Take, Deep: j.Parts[0].Deep})
	if err != nil {
		return nil, err
	}
	from, err := l[j.From.Machine].StartCarry(ctx, j.App, j.From.Placement, run.Carry{Job: j.ID, Side: run.Give, Deep: j.Parts[0].Deep})
	c.To, c.From = carry.Dial(to), carry.Dial(from)
	return itCarrying{c, len(j.Parts[0].Deep) > 0}, err
}

func (l itLine) End(ctx context.Context, j carry.Job) error {
	return errors.Join(
		l[j.To.Machine].EndCarry(ctx, j.App, j.To.Placement, run.Carry{Job: j.ID, Side: run.Take}),
		l[j.From.Machine].EndCarry(ctx, j.App, j.From.Placement, run.Carry{Job: j.ID, Side: run.Give}),
	)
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
	b := &bench{Runtime: r}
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
		if n, ok := strings.CutPrefix(l.Text, "ack "); ok {
			ack, _ = strconv.ParseInt(n, 10, 64)
		}
		_, _ = fmt.Sscanf(l.Text, "found %d of %d", &found, &of)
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
			t.Fatalf("%+v %v\nhere:\n%s\nfar:\n%s", j, err, tail(here, itApp), tail(far, itApp))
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
		to.until(t, itApp, "reading", func(run.AppState) bool { _, found, of = to.told(t); return found > 0 })
		ack, _, _ := from.told(t)
		if found < ack || found != of || ack <= last {
			t.Fatalf("acknowledged %d, found %d of %d", ack, found, of)
		}
		t.Logf("acknowledged %d before the move, found %d, none missing", ack, of)
		last = found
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
	for _, folder := range []string{DefaultFolders, "/var/lib/popcan-apps/attic"} {
		if _, err := os.Stat(folder + "/data/" + itApp); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(folder, err)
		}
	}
}

func tail(b *bench, app string) string {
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
