package apptest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var image = spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}

func fakeApps() (*Fake, *atomic.Int64) {
	var off atomic.Int64
	return &Fake{Fake: runtest.NewFake(func() time.Time { return time.Unix(1_800_000_000, off.Load()) }), Memory: 1 << 30, Disk: 2 << 30}, &off
}

func TestTheRuntimeOfAnotherMachinePassesTheSuite(t *testing.T) {
	t.Parallel()
	runtest.Run(t, func(t *testing.T) runtest.Bench {
		f, off := fakeApps()
		return runtest.Bench{Runtime: New(t, f).Far.Apps(), Image: image, Advance: func(d time.Duration) { off.Add(int64(d)) }}
	})
}

func slot(value string) run.Slot {
	p := runtest.Bench{Image: image}.Plan("demo", "1")
	s := run.Slot{Plan: p, Placement: 1}
	if value != "" {
		s.Plan.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:demo/KEY"}}
		s.Secrets = map[string]string{"stash:demo/KEY": value}
	}
	return s
}

func install(t *testing.T, r run.Runtime, s run.Slot) {
	t.Helper()
	for _, err := range []error{
		r.Pull(t.Context(), []spec.Image{image}, nil), r.Prepare(t.Context(), s), r.Start(t.Context(), s.Plan.App, s.Placement, 0),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestASecretIsNeverOnTheDiskOfTheHelper(t *testing.T) {
	t.Parallel()
	const secret = "only-while-it-is-needed"
	f, _ := fakeApps()
	m := New(t, f)
	install(t, m.Far.Apps(), slot(secret))
	seen := 0
	err := filepath.WalkDir(filepath.Dir(m.Dir), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if seen++; strings.Contains(string(b), secret) {
			t.Errorf("%s holds the secret", d.Name())
		}
		return err
	})
	if err != nil || seen < 2 {
		t.Fatal(seen, err)
	}
}

func TestWhatAProgramReadsAndPrintsIsNeverOnTheDiskOfTheHelper(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	f.Programs("demo", func(c run.Command) (run.Result, error) {
		return run.Result{Exit: 1, Out: "printed-" + c.Input}, nil
	})
	m := New(t, f)
	r := m.Far.Apps()
	install(t, r, slot(""))
	got, err := r.Do(t.Context(), "demo", 1, run.Command{Service: "web", User: "www-data", Args: []string{"php", "occ"}, Input: "only-while-it-is-needed"})
	if err != nil || got != (run.Result{Exit: 1, Out: "printed-only-while-it-is-needed"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if did := f.Did("demo"); len(did) != 1 || did[0].User != "www-data" || len(did[0].Args) != 2 {
		t.Fatalf("%+v", did)
	}
	f.Programs("demo", func(run.Command) (run.Result, error) { return run.Result{}, run.ErrLate })
	if _, err := r.Do(t.Context(), "demo", 1, run.Command{Service: "web", Args: []string{"php"}}); !errors.Is(err, run.ErrLate) {
		t.Fatal(err)
	}
	err = errors.Join(r.Stop(t.Context(), "demo", 1), filepath.WalkDir(filepath.Dir(m.Dir), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if strings.Contains(string(b), "only-while") {
			t.Errorf("%s holds what a program read or printed", d.Name())
		}
		return err
	}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestAProgramThatWasCutOffDoesNotRunTwice(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	begun, goOn := make(chan struct{}), make(chan struct{})
	f.Programs("demo", func(run.Command) (run.Result, error) {
		close(begun)
		<-goOn
		return run.Result{}, context.Canceled
	})
	m := New(t, f)
	r := m.Far.Apps()
	install(t, r, slot(""))
	done := make(chan error, 1)
	go func() {
		_, err := r.Do(t.Context(), "demo", 1, run.Command{Service: "web", Args: []string{"make-somebody"}})
		done <- err
	}()
	<-begun
	time.AfterFunc(100*time.Millisecond, func() { close(goOn) })
	m.Stop()
	m.Start()
	if err := <-done; !errors.Is(err, run.ErrUnavailable) {
		t.Fatal(err)
	}
	if n := len(f.Did("demo")); n != 1 {
		t.Fatalf("it ran %d times", n)
	}
}

// slow holds back every start until the test lets it go on.
type slow struct {
	*Fake
	begun  chan struct{}
	starts atomic.Int32
}

func (s *slow) Start(ctx context.Context, app string, placement int64, trial time.Duration) error {
	if s.starts.Add(1) == 1 {
		close(s.begun)
		<-ctx.Done()
		return ctx.Err()
	}
	return s.Fake.Start(ctx, app, placement, trial)
}

func TestAnUpdateOfTheHelperLeavesItsAppsRunning(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	s := &slow{Fake: f, begun: make(chan struct{})}
	m := New(t, s)
	r := m.Far.Apps()
	if err := errors.Join(r.Pull(t.Context(), []spec.Image{image}, nil), r.Prepare(t.Context(), slot(""))); err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { started <- r.Start(t.Context(), "demo", 1, 0) }()
	<-s.begun
	m.Stop()
	m.Start()
	if err := <-started; err != nil || s.starts.Load() != 2 {
		t.Fatalf("the start that was cut off: %v, begun %d times", err, s.starts.Load())
	}
	m.Stop()
	if list, err := f.State(t.Context()); err != nil || list[0].State != run.Healthy {
		t.Fatalf("without its helper: %+v %v", list, err)
	}
	m.Start()
	if list, err := r.State(t.Context()); err != nil || len(list) != 1 || list[0].State != run.Healthy {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestADoorLeadsToThePortItNames(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	f.Door = func(app, service string, port int) (net.Conn, error) {
		if app != "demo" || service != "web" || port != 80 {
			return nil, run.ErrNotFound
		}
		here, there := net.Pipe()
		go func() {
			b := make([]byte, 4)
			_, _ = io.ReadFull(there, b)
			_, _ = there.Write([]byte("got " + string(b)))
			_ = there.Close()
		}()
		return here, nil
	}
	r := New(t, f).Far.Apps()
	c, err := r.Dial(t.Context(), wire.AppPort{App: "demo", Service: "web", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte("ping"))
	if b, err := io.ReadAll(c); err != nil || string(b) != "got ping" {
		t.Fatalf("%q %v", b, err)
	}
	for _, to := range []wire.AppPort{{App: "demo", Service: "web", Port: 81}, {App: "other", Service: "web", Port: 80}} {
		if _, err := r.Dial(t.Context(), to); !errors.Is(err, run.ErrUnavailable) {
			t.Errorf("%+v: %v", to, err)
		}
	}
	for _, to := range []wire.AppPort{{App: "../demo", Service: "web", Port: 80}, {App: "demo", Service: "web\n", Port: 80}, {App: "demo", Service: "web"}} {
		if _, err := r.Dial(t.Context(), to); !errors.Is(err, run.ErrNotFound) {
			t.Errorf("%+v: %v", to, err)
		}
	}
}

func TestAMachineThatLeavesHasNoAppsLeft(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	m := New(t, f)
	install(t, m.Far.Apps(), slot(""))
	if err := m.Far.Leave(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.Known() || f.HasData("demo") || f.Has(image) {
		t.Fatal("something of the app is still there")
	}
}

func TestWhatFailsThereIsSaidHere(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	r := New(t, f).Far.Apps()
	f.Away(true)
	if _, err := r.State(t.Context()); !errors.Is(err, run.ErrUnavailable) {
		t.Error(err)
	}
	f.Away(false)
	if err := New(t, short{f}).Far.Apps().Start(t.Context(), "demo", 1, 0); !errors.Is(err, run.ErrMemory) || !errors.As(err, new(run.Short)) {
		t.Error(err)
	}
	if err := New(t, nil).Far.Apps().Stop(t.Context(), "demo", 1); !errors.Is(err, run.ErrUnavailable) {
		t.Error(err)
	}
	if err := New(t, download{f}).Far.Apps().Pull(t.Context(), []spec.Image{image}, nil); !errors.Is(err, devices.ErrDownload) {
		t.Error(err)
	}
	facts, err := New(t, f).Far.Facts(t.Context())
	if err != nil || facts.Apps != (wire.AppsRoom{Memory: 1 << 30, Disk: 2 << 30}) {
		t.Error(facts.Apps, err)
	}
}

type short struct{ *Fake }

func (short) Start(context.Context, string, int64, time.Duration) error {
	return run.Short{Missing: 5}
}

type download struct{ *Fake }

func (download) Pull(context.Context, []spec.Image, func(devices.Fetched)) error {
	return devices.ErrDownload
}

var _ helper.Apps = short{}

func TestALargePartOfAFileComesInPieces(t *testing.T) {
	t.Parallel()
	f, _ := fakeApps()
	r := New(t, f).Far.Apps()
	install(t, r, slot(""))
	id, part := strings.Repeat("A", 26), bytes.Repeat([]byte("0123456789abcdef"), run.MaxDataPart/16)
	do := func(o run.DataOrder) run.DataAnswer {
		t.Helper()
		o.ID = id
		a, err := r.Data(t.Context(), "demo", 1, o)
		if err != nil {
			t.Fatal(o.Do, err)
		}
		return a
	}
	do(run.DataOrder{Do: run.DataBegin, Path: "film", Size: int64(len(part))})
	if a := do(run.DataOrder{Do: run.DataPart, Part: part}); a.Done != int64(len(part)) {
		t.Fatalf("%+v", a)
	}
	if a := do(run.DataOrder{Do: run.DataFinish}); len(a.Entries) != 1 || a.Entries[0].Size != int64(len(part)) {
		t.Fatalf("%+v", a)
	}
}
