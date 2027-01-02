package app

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestAnEndByClosingIsToldFromAnEndOfItsOwn(t *testing.T) {
	t.Parallel()
	from := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		name         string
		opened, told time.Duration
		left, want   bool
	}{
		{name: "gone before it was closed", told: goneWait - time.Millisecond},
		{name: "gone when it was closed", told: goneWait, want: true},
		{name: "gone much later", told: followed + time.Second},
		{name: "left open by the phone", told: goneWait, left: true},
		{name: "the old end while the new start is on its way", opened: 2 * time.Second, told: 4 * time.Second, want: true},
		{name: "the new start ended", opened: 2 * time.Second, told: 5 * time.Second},
	} {
		now := from
		s := &appStarts{now: func() time.Time { return now }}
		s.opens(notesApp)
		s.closing(notesApp)
		if c.left {
			s.leftOpen(notesApp)
		}
		if c.opened > 0 {
			now = from.Add(c.opened)
			s.opens(notesApp)
		}
		now = from.Add(c.told)
		if got := s.byPopcan(notesApp); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
		if s.byPopcan(notesApp + "@10") {
			t.Errorf("%s: its copy counts too", c.name)
		}
	}
	(*appStarts)(nil).closing(notesApp)
	if (*appStarts)(nil).byPopcan(notesApp) {
		t.Error("nobody notes what is closed")
	}
}

func (e openedEnv) tells() {
	e.t.Helper()
	e.features(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureAppEnded) })
	e.home()
	e.ready()
	e.passes()
}

func (e openedEnv) later(d time.Duration) {
	s := &e.a.starts
	s.mu.Lock()
	s.now = func() time.Time { return time.Now().Add(d) }
	s.mu.Unlock()
}

func (e openedEnv) ends(kind string) {
	(&bridge{a: e.a, now: time.Now}).event(e.t.Context(), deviceapi.Event{Name: deviceapi.EventAppEnded, Data: mustJSON(map[string]any{"package": ruledApp, "display": 0, "kind": kind})})
}

func (e openedEnv) notice() *apps.AppClosed {
	e.t.Helper()
	_, r := e.overview(e.owner)
	return r.Closed
}

func TestAnAppPopcanClosedDidNotCloseItself(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.tells()
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	e.fires()
	e.runIs(runs.StatusDone)
	e.closes("the automation is over")
	e.later(goneWait + time.Second)
	if e.ends(deviceapi.ClosedQuit); e.notice() != nil {
		t.Fatal("the end of an app Popcan closed is shown as its own")
	}
	e.a.ownerOpened(t.Context(), ruledApp)
	e.later(2*goneWait + 2*time.Second)
	if e.ends(deviceapi.ClosedCrash); e.notice() == nil {
		t.Fatal("the end of the owner's start after it is not shown")
	}
}

func TestAnAppThePhoneKeptCanStillCloseItself(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.tells()
	e.dev.Update(func(s *deviceapitest.State) { s.Kept = map[string]string{ruledApp: deviceapi.KeptPlaying} })
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	e.fires()
	e.runIs(runs.StatusDone)
	e.until("the phone is asked", func() bool { return slices.Contains(e.state().CloseCalls, ruledApp) })
	e.a.syncSlots(t.Context())
	e.later(goneWait + time.Second)
	if e.ends(deviceapi.ClosedCrash); e.notice() == nil {
		t.Fatal("the crash of an app that was left open is not shown")
	}
}

func TestAnAppThatEndsItselfInAnAutomation(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.tells()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Ends = map[string]deviceapi.AppEnded{ruledApp: {Kind: deviceapi.ClosedCrash}}
	})
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	e.fires()
	e.runIs(runs.StatusFailed)
	e.closes("its dead window goes with the automation")
	e.until("the owner is told", func() bool { return e.notice() != nil })
	e.passes()
	if c := e.notice(); c == nil || c.Kind != deviceapi.ClosedCrash {
		t.Fatalf("the notice went with the window: %+v", c)
	}
	if err := e.a.Fleet.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.until("another start of the phone ends it", func() bool { e.passes(); return e.notice() == nil })
}

func TestPhonesThatKnowOnlyOneOfClosingAndEnds(t *testing.T) {
	t.Parallel()
	for name, known := range map[string][]string{"neither": nil, "closing": {deviceapi.FeatureAppClose}, "ends": {deviceapi.FeatureAppEnded}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newOpenedEnv(t)
			e.features(func(s *deviceapitest.State) {
				s.Features = append(slices.DeleteFunc(s.Features, func(f string) bool { return f == deviceapi.FeatureAppClose }), known...)
			})
			e.home()
			e.ownDisplay()
			e.ready()
			e.task(tasks.Input{Ref: "com-example-shop#visit"})
			e.fires()
			e.runIs(runs.StatusDone)
			if name == "closing" {
				e.closes("this image can close")
			} else {
				e.stays("this image cannot close")
				e.until("it is frozen at least", func() bool { return e.state().Frozen[ruledApp] })
			}
			if c := e.notice(); c != nil {
				t.Fatalf("%+v", c)
			}
		})
	}
}
