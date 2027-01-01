package runtest

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Bench is one runtime on a machine without apps.
type Bench struct {
	Runtime run.Runtime
	// Image is a small one, by digest, that runs until it is stopped.
	Image spec.Image
	// Advance moves the time of the runtime. Without it the cases that wait are left out.
	Advance func(time.Duration)
	// Wait is how long an app may need to become healthy; 0 is at once.
	Wait time.Duration
	// Seat is a further disk of the machine, and Plug connects it or takes it away. Without them the cases about disks are
	// left out.
	Seat string
	Plug func(in bool)
}

// Plan is an app of one service, version by version different.
func (b Bench) Plan(app, version string) spec.Plan {
	return spec.Plan{
		App: app, Title: "Test", Order: []string{"web"}, Network: spec.Network{Exit: spec.NoExit},
		Folders: []spec.Folder{{Kind: spec.Own, Name: "data", From: "web"}},
		Services: []spec.Service{{
			Name: "web", Image: b.Image, Env: []spec.Var{{Name: "VERSION", Value: spec.Plain(version)}},
			Mounts: []spec.Mount{{Kind: spec.FromOwn, Name: "data", Target: "/data"}},
			Limits: spec.Limits{Memory: 64 << 20, MemoryAndSwap: 64 << 20, Processes: 64}, Restart: spec.Restart{When: spec.RestartUnasked},
		}},
	}
}

// Run is the suite. Every case gets a bench of its own.
func Run(t *testing.T, factory func(t *testing.T) Bench) {
	const app = "suite"
	want := func(t *testing.T, err, target error) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("%v, want %v", err, target)
		}
	}
	twice := func(t *testing.T, call func() error) {
		t.Helper()
		for range 2 {
			if err := call(); err != nil {
				t.Fatal(err)
			}
		}
	}
	state := func(t *testing.T, b Bench) (run.AppState, bool) {
		t.Helper()
		all, err := b.Runtime.State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.App == app {
				return s, true
			}
		}
		return run.AppState{}, false
	}
	until := func(t *testing.T, b Bench, want run.State) run.AppState {
		t.Helper()
		for end := time.Now().Add(b.Wait); ; time.Sleep(100 * time.Millisecond) {
			s, _ := state(t, b)
			if s.State == want {
				return s
			}
			if !time.Now().Before(end) {
				t.Fatalf("%+v, want %s", s, want)
			}
		}
	}
	prepared := func(t *testing.T, version string, placement int64) (Bench, run.Slot) {
		t.Helper()
		b := factory(t)
		s := run.Slot{Plan: b.Plan(app, version), Placement: placement}
		twice(t, func() error { return b.Runtime.Pull(t.Context(), []spec.Image{b.Image}, nil) })
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		return b, s
	}

	t.Run("a life", func(t *testing.T) {
		b, s := prepared(t, "1", 1)
		h, err := spec.Hash(s.Plan)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := state(t, b); got.State != run.Prepared || got.Placement != 1 || got.Plan != h || got.Next != "" || got.Trial {
			t.Fatalf("%+v", got)
		}
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		if got := until(t, b, run.Healthy); len(got.Services) != 1 || got.Services[0].Service != "web" || got.Services[0].State != run.Healthy {
			t.Fatalf("%+v", got)
		}
		if _, err := b.Runtime.Logs(t.Context(), app, "web", time.Time{}, 10); err != nil {
			t.Fatal(err)
		}
		_, err = b.Runtime.Logs(t.Context(), app, "other", time.Time{}, 10)
		want(t, err, run.ErrNotFound)
		want(t, b.Runtime.Remove(t.Context(), app, 1, true), run.ErrState)
		twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		until(t, b, run.Stopped)
		twice(t, func() error { return b.Runtime.Remove(t.Context(), app, 1, true) })
		if got, ok := state(t, b); ok {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("nothing is there", func(t *testing.T) {
		b := factory(t)
		s := run.Slot{Plan: b.Plan(app, "1"), Placement: 1}
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrMissing)
		want(t, b.Runtime.Start(t.Context(), app, 1, 0), run.ErrNotFound)
		want(t, b.Runtime.Stop(t.Context(), app, 1), run.ErrNotFound)
		want(t, b.Runtime.Confirm(t.Context(), app, 1), run.ErrNotFound)
		_, err := b.Runtime.Logs(t.Context(), app, "", time.Time{}, 10)
		want(t, err, run.ErrNotFound)
		s.Placement = 0
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrInvalid)
		want(t, b.Runtime.Pull(t.Context(), []spec.Image{{Source: b.Image.Source, Tag: "latest"}}, nil), run.ErrInvalid)
	})

	t.Run("a program runs in a service that runs", func(t *testing.T) {
		b, _ := prepared(t, "1", 1)
		do := func(c run.Command) (run.Result, error) { return b.Runtime.Do(t.Context(), app, 1, c) }
		none := run.Command{Service: "web", Args: []string{"popcan-has-no-such-program"}}
		_, err := do(none)
		want(t, err, run.ErrState)
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		until(t, b, run.Healthy)
		if got, err := do(none); err != nil || got.Exit != run.NoProgram {
			t.Fatalf("%+v %v", got, err)
		}
		_, err = do(run.Command{Service: "other", Args: none.Args})
		want(t, err, run.ErrNotFound)
		for _, bad := range []run.Command{{Service: "web"}, {Service: "../web", Args: none.Args}, {Service: "web", User: "a b", Args: none.Args}, {Service: "web", Args: none.Args, Input: "\x10\x11"}} {
			_, err = do(bad)
			want(t, err, run.ErrInvalid)
		}
		twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		_, err = do(none)
		want(t, err, run.ErrState)
	})

	t.Run("a new plan waits for the old one to stop", func(t *testing.T) {
		b, s := prepared(t, "1", 1)
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		old := until(t, b, run.Healthy)
		s.Plan = b.Plan(app, "2")
		next, err := spec.Hash(s.Plan)
		if err != nil {
			t.Fatal(err)
		}
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		if got := until(t, b, run.Healthy); got.Plan != old.Plan || got.Next != next {
			t.Fatalf("%+v", got)
		}
		want(t, b.Runtime.Start(t.Context(), app, 1, 0), run.ErrState)
		twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		if got := until(t, b, run.Healthy); got.Plan != next || got.Next != "" {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("another address makes other containers where it is held", func(t *testing.T) {
		b := factory(t)
		s := run.Slot{Plan: b.Plan(app, "1"), Placement: 1, Address: "http://192.0.2.1:8101"}
		again := func(held bool) {
			t.Helper()
			twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
			twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
			until(t, b, run.Healthy)
			s.Address += "1"
			twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
			if held {
				want(t, b.Runtime.Start(t.Context(), app, 1, 0), run.ErrState)
			}
			twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
			twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
			twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		}
		twice(t, func() error { return b.Runtime.Pull(t.Context(), []spec.Image{b.Image}, nil) })
		again(false)
		s.Plan.Services[0].Env = append(s.Plan.Services[0].Env, spec.Var{Name: "URL", Value: spec.Text{{Address: spec.AddressWhole}}})
		s.Address = "http://192.0.2.1:8101"
		again(true)
		s.Address = ""
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrInvalid)
	})

	t.Run("a late call does not reach what came back", func(t *testing.T) {
		b, s := prepared(t, "1", 3)
		for _, call := range []func(int64) error{
			func(p int64) error { return b.Runtime.Start(t.Context(), app, p, 0) },
			func(p int64) error { return b.Runtime.Confirm(t.Context(), app, p) },
			func(p int64) error { return b.Runtime.Stop(t.Context(), app, p) },
			func(p int64) error { return b.Runtime.Remove(t.Context(), app, p, true) },
			func(p int64) error {
				return b.Runtime.Dump(t.Context(), app, p, spec.Database{Service: "web", Kind: "sqlite"})
			},
			func(p int64) error {
				_, err := b.Runtime.Do(t.Context(), app, p, run.Command{Service: "web", Args: []string{"true"}})
				return err
			},
		} {
			want(t, call(2), run.ErrPlacement)
			want(t, call(4), run.ErrNotFound)
		}
		twice(t, func() error { return b.Runtime.Remove(t.Context(), app, 3, false) })
		s.Placement = 2
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrPlacement)
		want(t, b.Runtime.Remove(t.Context(), app, 2, true), run.ErrPlacement)
		s.Placement = 4
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
	})

	t.Run("the files of the owner come before the plan", func(t *testing.T) {
		b := factory(t)
		data := []byte("one\n")
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		p := b.Plan(app, "1")
		p.Files = []spec.File{{Path: "a.conf", Sum: sum, Size: int64(len(data))}}
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromFiles, Name: "a.conf", Target: "/etc/a.conf", ReadOnly: true})
		s := run.Slot{Plan: p, Placement: 1}
		twice(t, func() error { return b.Runtime.Pull(t.Context(), []spec.Image{b.Image}, nil) })
		missing := func(want ...string) {
			t.Helper()
			got, err := b.Runtime.MissingFiles(t.Context(), app, []string{sum})
			if err != nil || !slices.Equal(got, want) {
				t.Fatal(got, err)
			}
		}
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrFiles)
		if _, ok := state(t, b); ok {
			t.Fatal("a plan without its files left something")
		}
		missing(sum)
		want(t, b.Runtime.PutFile(t.Context(), app, sum, []byte("two\n")), run.ErrInvalid)
		missing(sum)
		twice(t, func() error { return b.Runtime.PutFile(t.Context(), app, sum, data) })
		missing()
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		until(t, b, run.Healthy)
		s.Plan = b.Plan(app, "2")
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		missing()
		twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		missing(sum)
		twice(t, func() error { return b.Runtime.Remove(t.Context(), app, 1, false) })
	})

	t.Run("the owner sends a file into the own folder", func(t *testing.T) {
		b, _ := prepared(t, "1", 1)
		d, err := run.DataOf(b.Runtime)
		if err != nil {
			t.Fatal(err)
		}
		do := func(o run.DataOrder) (run.DataAnswer, error) { return d.Data(t.Context(), app, 1, o) }
		send := func(id string, over bool, data string) error {
			t.Helper()
			if _, err := do(run.DataOrder{Do: run.DataBegin, ID: id, Path: "films/one.bin", Size: int64(len(data)), Over: over}); err != nil {
				return err
			}
			half := len(data) / 2
			_, err := do(run.DataOrder{Do: run.DataFinish, ID: id})
			want(t, err, run.ErrPart)
			twice(t, func() error {
				a, err := do(run.DataOrder{Do: run.DataPart, ID: id, Part: []byte(data[:half])})
				if err == nil && a.Done != int64(half) {
					t.Fatalf("%+v", a)
				}
				return err
			})
			_, err = do(run.DataOrder{Do: run.DataPart, ID: id, At: 1, Part: []byte(data[half:])})
			want(t, err, run.ErrPart)
			if _, err := do(run.DataOrder{Do: run.DataList, Path: "films/one.bin"}); err == nil {
				t.Fatal("a file is a folder")
			}
			if a, err := do(run.DataOrder{Do: run.DataState, ID: id}); err != nil || a.Done != int64(half) || a.Size != int64(len(data)) || a.Path != "films/one.bin" {
				t.Fatalf("%+v %v", a, err)
			}
			if _, err := do(run.DataOrder{Do: run.DataPart, ID: id, At: int64(half), Part: []byte(data[half:])}); err != nil {
				t.Fatal(err)
			}
			a, err := do(run.DataOrder{Do: run.DataFinish, ID: id})
			if err == nil && (len(a.Entries) != 1 || a.Entries[0].Name != "one.bin" || a.Entries[0].Size != int64(len(data)) || a.Path != "films") {
				t.Fatalf("%+v", a)
			}
			return err
		}
		one, two := strings.Repeat("A", 26), strings.Repeat("B", 26)
		if err := send(one, false, "0123456789"); err != nil {
			t.Fatal(err)
		}
		_, err = do(run.DataOrder{Do: run.DataState, ID: one})
		want(t, err, run.ErrNotFound)
		want(t, send(two, false, "abcdef"), run.ErrThere)
		if err := send(two, true, "abcdef"); err != nil {
			t.Fatal(err)
		}
		if a, err := do(run.DataOrder{Do: run.DataList, Path: "."}); err != nil || !slices.ContainsFunc(a.Entries, func(e run.DataEntry) bool { return e.Name == "films" && e.Folder }) {
			t.Fatalf("%+v %v", a, err)
		}
		for _, bad := range []string{"../x", "/x", "a/../../x", "", ".popcan/x", "a//b", "a\nb"} {
			_, err := do(run.DataOrder{Do: run.DataBegin, ID: one, Path: bad, Size: 1})
			want(t, err, run.ErrInvalid)
		}
	})

	t.Run("an app waits for its disk", func(t *testing.T) {
		b := factory(t)
		if b.Seat == "" {
			t.Skip("this machine has one disk")
		}
		s := run.Slot{Plan: b.Plan(app, "1"), Placement: 1, Seat: b.Seat}
		twice(t, func() error { return b.Runtime.Pull(t.Context(), []spec.Image{b.Image}, nil) })
		b.Plug(false)
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrAway)
		if got, ok := state(t, b); ok {
			t.Fatalf("an app without its disk left something: %+v", got)
		}
		b.Plug(true)
		twice(t, func() error { return b.Runtime.Prepare(t.Context(), s) })
		main := s
		main.Seat = ""
		want(t, b.Runtime.Prepare(t.Context(), main), run.ErrState)
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, 0) })
		if got := until(t, b, run.Healthy); got.Seat != b.Seat || got.Why != "" {
			t.Fatalf("%+v", got)
		}
		main.Placement = 2
		want(t, b.Runtime.Prepare(t.Context(), main), run.ErrState)
		b.Plug(false)
		if got := until(t, b, run.Stopped); got.Why != run.WhyAway || got.Seat != b.Seat {
			t.Fatalf("%+v", got)
		}
		want(t, b.Runtime.Start(t.Context(), app, 1, 0), run.ErrAway)
		want(t, b.Runtime.Prepare(t.Context(), s), run.ErrAway)
		b.Plug(true)
		if got := until(t, b, run.Healthy); got.Why != "" {
			t.Fatalf("%+v", got)
		}
		b.Plug(false)
		until(t, b, run.Stopped)
		twice(t, func() error { return b.Runtime.Stop(t.Context(), app, 1) })
		want(t, b.Runtime.Remove(t.Context(), app, 1, true), run.ErrAway)
		b.Plug(true)
		if got := until(t, b, run.Stopped); got.Why != "" {
			t.Fatalf("an app the owner stopped started with its disk: %+v", got)
		}
		b.Plug(false)
		twice(t, func() error { return b.Runtime.Remove(t.Context(), app, 1, false) })
		b.Plug(true)
		twice(t, func() error { return b.Runtime.Remove(t.Context(), app, 1, true) })
	})

	t.Run("the rooms of the disks", func(t *testing.T) {
		b := factory(t)
		if b.Seat == "" {
			t.Skip("this machine has one disk")
		}
		seats, err := run.SeatsOf(b.Runtime)
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skip("nobody asks this runtime for them")
		}
		if err != nil {
			t.Fatal(err)
		}
		look := func(ready bool) {
			t.Helper()
			all, err := seats.Rooms(t.Context())
			if err != nil || len(all) != 2 || all[0].Seat != "" || !all[0].Ready || all[1].Seat != b.Seat || all[1].Ready != ready || (all[1].Free < 0) == ready {
				t.Fatalf("%+v %v", all, err)
			}
		}
		look(true)
		b.Plug(false)
		look(false)
		_, err = run.RoomOf(t.Context(), b.Runtime, b.Seat)
		want(t, err, run.ErrAway)
		b.Plug(true)
		if r, err := run.RoomOf(t.Context(), b.Runtime, b.Seat); err != nil || r.Seat != b.Seat {
			t.Fatalf("%+v %v", r, err)
		}
	})

	t.Run("a trial ends by itself", func(t *testing.T) {
		b, _ := prepared(t, "1", 1)
		if b.Advance == nil {
			t.Skip("the time of this runtime is not ours")
		}
		want(t, b.Runtime.Start(t.Context(), app, 1, run.MaxTrial+1), run.ErrInvalid)
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, time.Minute) })
		if got := until(t, b, run.Healthy); !got.Trial {
			t.Fatalf("%+v", got)
		}
		b.Advance(time.Minute)
		if got := until(t, b, run.Stopped); got.Trial {
			t.Fatalf("%+v", got)
		}
		want(t, b.Runtime.Confirm(t.Context(), app, 1), run.ErrState)
		twice(t, func() error { return b.Runtime.Start(t.Context(), app, 1, time.Minute) })
		twice(t, func() error { return b.Runtime.Confirm(t.Context(), app, 1) })
		b.Advance(time.Hour)
		if got := until(t, b, run.Healthy); got.Trial {
			t.Fatalf("%+v", got)
		}
	})
}
