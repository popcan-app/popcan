package serverapps_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// writesOnDisk is an app on a further disk that is to write to Popcan.
func writesOnDisk(t *testing.T, also ...func(r *rig)) *wrote {
	t.Helper()
	return writes(t, writing, append([]func(*rig){(*rig).disk}, also...)...)
}

func (w *wrote) demoRow() (seat, state, code string) {
	w.t.Helper()
	w.advance(time.Minute)
	w.m.Look(w.t.Context())
	r := did[serverapps.ServerAppDetail](w.t)(w.m.Get(w.t.Context(), "demo"))
	return r.Seat, string(r.State), r.Code
}

func (w *wrote) posts(want error) {
	w.t.Helper()
	for name, f := range map[string]func() (string, error){
		"setup": func() (string, error) { return w.m.Posts().Setup(w.t.Context(), "demo") },
		"test":  func() (string, error) { return w.m.Posts().Try(w.t.Context(), "demo") },
	} {
		if _, err := f(); !errors.Is(err, want) {
			w.t.Errorf("%s: %v, not %v", name, err, want)
		}
	}
}

func TestAnAppWithoutItsDiskIsNotSetUpToWrite(t *testing.T) {
	t.Parallel()
	w := writesOnDisk(t)
	w.arrange(true)
	w.pulled()
	if seat, _, code := w.demoRow(); seat != big || code != serverapps.CodeDiskAway {
		t.Fatal(seat, code)
	}
	w.posts(appposts.ErrDiskAway)
	w.stands(appposts.Working, appposts.Working)
	w.back()
	if _, state, code := w.demoRow(); state != string(serverapps.Running) || code != "" {
		t.Fatal(state, code)
	}
	w.good(did[string](t)(w.m.Posts().Try(t.Context(), "demo")))
	w.stands(appposts.Working, appposts.Working)
}

func TestADiskThatGoesWhileAnAppIsSetUpIsNoFaultOfTheApp(t *testing.T) {
	t.Parallel()
	w := writesOnDisk(t)
	w.s.set(func() { w.s.sick, w.s.deaf = true, true })
	w.pulled()
	w.arrange(true)
	w.stands(appposts.Wanted, appposts.Wanted)
	w.back()
	w.arrange(false)
	w.stands(appposts.Failed, appposts.Failed)
	w.s.set(func() { w.s.sick, w.s.deaf = false, false })
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
}

func TestTriesWithoutTheDiskAreNotCounted(t *testing.T) {
	t.Parallel()
	w := writesOnDisk(t, func(r *rig) { r.unfollowed = false })
	ready := func() bool {
		return did[appposts.Way](t)(w.w.Way(t.Context(), "demo", appposts.Mail)).State == appposts.Working && !w.m.Works()
	}
	w.until("both ways", ready)
	var tries atomic.Int32
	w.m.Hook(func(s serverapps.Step, when string) {
		if s == serverapps.StepSettings && when == "before" {
			tries.Add(1)
			w.pulled()
		}
	})
	w.s.set(func() { w.s.deaf = true })
	w.good(did[string](t)(w.m.Posts().Setup(t.Context(), "demo")))
	// One more than the tries that count.
	for n := range 4 {
		w.until("a try without the disk", func() bool {
			_, _, code := w.demoRow()
			if code != serverapps.CodeDiskAway && !w.m.Works() {
				w.m.FollowArrangements(t.Context())
			}
			return code == serverapps.CodeDiskAway && !w.m.Works()
		})
		w.stands(appposts.Wanted, appposts.Wanted)
		if got := int(tries.Load()); got <= n {
			t.Fatal(got, n)
		}
		if n == 3 {
			w.m.Hook(func(serverapps.Step, string) {})
			w.s.set(func() { w.s.deaf = false })
		}
		w.back()
	}
	w.until("both ways again", func() bool {
		if w.demoRow(); !w.m.Works() {
			w.m.FollowArrangements(t.Context())
		}
		return ready()
	})
}

func TestAnAppThatBeginsEmptyIsToldAgainToWrite(t *testing.T) {
	t.Parallel()
	w := writesOnDisk(t)
	w.s.set(func() { w.s.to = "https://mine.example" })
	w.arrange(true)
	w.stands(appposts.Yours, appposts.Working)
	w.pulled()
	w.forget()
	if _, _, code := w.demoRow(); code != serverapps.CodeNoData {
		t.Fatal(code)
	}
	w.posts(appposts.ErrNoData)
	w.s.set(func() { w.s.to, w.s.senders = "", nil })
	w.good(did[serverapps.ServerJob](t)(w.m.StartEmpty(t.Context(), "demo", owner)).ID)
	w.stands(appposts.Wanted, appposts.Wanted)
	w.arrange(false)
	w.stands(appposts.Working, appposts.Working)
}

func TestAWayByHandStaysOpenOnceItWorks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newRig(t)
	w := &ways{st: r.st, came: map[appposts.Kind]int{}}
	r.posting = w
	r.server()
	r.serve()
	r.disk()
	r.onDisk(keeping("1"), big)
	r.good(did[string](t)(r.m.Posts().Setup(ctx, app)))
	if err := w.put(ctx, app, appposts.Message, appposts.Working, ""); err != nil {
		t.Fatal(err)
	}
	both := func() {
		t.Helper()
		r.box.mu.Lock()
		defer r.box.mu.Unlock()
		if got := r.box.slot.Plan.Ways(); !slices.ContainsFunc(got, func(x spec.Way) bool { return x.Name == spec.WayMessages }) || len(got) != 2 {
			t.Error(got)
		}
	}
	r.good(did[serverapps.ServerJob](t)(r.m.Restart(ctx, app, owner)).ID)
	both()
	r.pulled()
	r.forget()
	r.looked()
	r.good(did[serverapps.ServerJob](t)(r.m.StartEmpty(ctx, app, owner)).ID)
	both()
	if got := did[appposts.Way](t)(w.Way(ctx, app, appposts.Message)); got.State != appposts.Hand {
		t.Error("the app is empty and nobody entered anything", got.State)
	}
}
