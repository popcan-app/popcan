package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// trialRig is a machine whose clocks the test sets.
type trialRig struct {
	f    *fakeEngine
	p    *Provider
	url  string
	dir  string
	boot atomic.Value
	up   atomic.Int64
	wall atomic.Int64
}

func (r *trialRig) process() *Provider {
	p := New(func(context.Context) Config {
		return Config{Socket: r.url, Image: "ghcr.io/popcan-app/device:16", SidecarImage: "ghcr.io/popcan-app/popcan:test", ProcDevices: "testdata/proc-devices", Dir: r.dir}
	}, func() time.Time { return time.Unix(r.wall.Load(), 0) })
	p.clock = clock{boot: func() (string, error) { return r.boot.Load().(string), nil }, up: func() (time.Duration, error) { return time.Duration(r.up.Load()), nil }}
	p.watching.Store(true)
	return p
}

func newTrial(t *testing.T) *trialRig {
	t.Helper()
	f, hs := startFake(t)
	r := &trialRig{f: f, url: hs.URL, dir: filepath.Join(t.TempDir(), "phone")}
	r.boot.Store("one")
	r.up.Store(int64(time.Hour))
	r.wall.Store(1_800_000_000)
	r.p = r.process()
	if _, err := r.p.Create(t.Context(), devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *trialRig) passes(d time.Duration) {
	r.up.Add(int64(d))
	r.wall.Add(int64(d / time.Second))
}

func (r *trialRig) runs(t *testing.T) bool {
	t.Helper()
	d, err := r.p.Get(t.Context(), "phone")
	if err != nil {
		t.Fatal(err)
	}
	return d.State == devices.Running
}

func look(t *testing.T, p *Provider) {
	t.Helper()
	p.endTrials(t.Context(), map[string]bool{})
}

func TestAPhoneNobodyConfirmsStops(t *testing.T) {
	const most = 10 * time.Minute
	for name, c := range map[string]struct {
		then  func(r *trialRig)
		stops bool
	}{
		"in time":                        {func(r *trialRig) { r.passes(most - time.Second) }, false},
		"too late":                       {func(r *trialRig) { r.passes(most) }, true},
		"the clock is set back":          {func(r *trialRig) { r.passes(most); r.wall.Add(-90_000) }, true},
		"set back before the end":        {func(r *trialRig) { r.wall.Add(-90_000) }, false},
		"set forward":                    {func(r *trialRig) { r.wall.Add(90_000) }, true},
		"another process":                {func(r *trialRig) { r.p = r.process(); r.passes(most) }, true},
		"another process in time":        {func(r *trialRig) { r.p = r.process() }, false},
		"after a power cut":              {func(r *trialRig) { r.p = r.process(); r.boot.Store("two"); r.up.Store(0) }, true},
		"a file that cannot be read":     {func(r *trialRig) { _ = os.WriteFile(filepath.Join(r.dir, "trial-phone.json"), []byte("{"), 0o600) }, true},
		"the uptime is less than before": {func(r *trialRig) { r.up.Store(0); r.wall.Add(700) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTrial(t)
			if err := r.p.StartOnTrial(t.Context(), "phone", most); err != nil {
				t.Fatal(err)
			}
			look(t, r.p)
			if !r.runs(t) || !r.p.OnTrial("phone") {
				t.Fatal("it does not run on trial")
			}
			c.then(r)
			err := error(nil)
			if c.stops {
				if err = r.p.ConfirmTrial(t.Context(), "phone"); !errors.Is(err, devices.ErrState) {
					t.Fatalf("confirmed after its end: %v", err)
				}
			}
			look(t, r.p)
			if r.runs(t) == c.stops || r.p.OnTrial("phone") == c.stops {
				t.Fatalf("runs %v, on trial %v", r.runs(t), r.p.OnTrial("phone"))
			}
			if c.stops {
				return
			}
			if err := errors.Join(r.p.ConfirmTrial(t.Context(), "phone"), r.p.ConfirmTrial(t.Context(), "phone")); err != nil {
				t.Fatal(err)
			}
			r.passes(24 * time.Hour)
			look(t, r.p)
			if !r.runs(t) || r.p.OnTrial("phone") {
				t.Fatal("a phone that was confirmed stopped")
			}
		})
	}
}

func TestTheEndOfATrialIsOnTheDiskBeforeThePhoneRuns(t *testing.T) {
	r := newTrial(t)
	seen := false
	r.f.started = func(c *fakeContainer) {
		if c.Name == "popcan-phone" {
			_, err := os.Stat(filepath.Join(r.dir, "trial-phone.json"))
			seen = err == nil
		}
	}
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); err != nil || !seen {
		t.Fatal(err, seen)
	}
}

func TestATrialNeedsSomebodyWhoEndsIt(t *testing.T) {
	r := newTrial(t)
	r.p.watching.Store(false)
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); !errors.Is(err, devices.ErrUnavailable) || r.runs(t) {
		t.Fatal(err)
	}
	r.p.watching.Store(true)
	if err := os.WriteFile(r.dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); !errors.Is(err, devices.ErrUnavailable) || r.runs(t) {
		t.Fatal("a deadline that is not on the disk", err)
	}
}

func TestATrialEndsWithAnyOrderForThePhone(t *testing.T) {
	for name, c := range map[string]struct {
		order func(p *Provider) error
		runs  bool
	}{
		"start": {func(p *Provider) error { return p.Start(t.Context(), "phone") }, true},
		"stop":  {func(p *Provider) error { return p.Stop(t.Context(), "phone") }, false},
	} {
		r := newTrial(t)
		if err := errors.Join(r.p.StartOnTrial(t.Context(), "phone", time.Minute), c.order(r.p)); err != nil {
			t.Fatal(name, err)
		}
		r.passes(time.Hour)
		look(t, r.p)
		if r.runs(t) != c.runs || r.p.OnTrial("phone") {
			t.Fatal(name)
		}
	}
}

func TestAPhoneThatDoesNotStartOnTrialIsOff(t *testing.T) {
	r := newTrial(t)
	r.f.stopping = "popcan-phone-sidecar"
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); err == nil {
		t.Fatal("no error")
	}
	if r.f.containers["popcan-phone"].Status == "running" || r.p.OnTrial("phone") {
		t.Fatal("half a phone runs on")
	}
}

func TestASidecarThatHangsDoesNotKeepThePhoneOnTrialGoing(t *testing.T) {
	r := newTrial(t)
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); err != nil {
		t.Fatal(err)
	}
	r.passes(time.Minute)
	r.f.stuck = "popcan-phone-sidecar"
	look(t, r.p)
	if r.f.containers["popcan-phone"].Status == "running" || !r.p.OnTrial("phone") {
		t.Fatal("the phone runs on, or nobody tries again")
	}
	r.f.stuck = ""
	look(t, r.p)
	if r.f.containers["popcan-phone-sidecar"].Status == "running" || r.p.OnTrial("phone") {
		t.Fatal("the sidecar runs on")
	}
}

func TestTheWatchBeginsWithTheTrialsOfBefore(t *testing.T) {
	r := newTrial(t)
	if err := r.p.StartOnTrial(t.Context(), "phone", time.Minute); err != nil {
		t.Fatal(err)
	}
	r.boot.Store("two")
	events, err := r.p.Events(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	next := r.process()
	next.watching.Store(false)
	go func() { defer close(over); next.WatchTrials(ctx) }()
	for e := range events {
		if e.State == devices.Stopped {
			break
		}
	}
	stop()
	<-over
	if next.watching.Load() || r.runs(t) {
		t.Fatal("still there")
	}
}
