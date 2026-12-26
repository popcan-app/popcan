package podman

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheAppsOfAnEarlierBondAreOffAndHoldNobodyBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(r.Belong("one"))
	must(r.put("notes", func(x *record) { *x = record{Placement: 900, Next: "h", Runs: "h", Wanted: true, Until: time.Now()} }))
	must(r.put("gone", func(x *record) { *x = record{Placement: 900, Removed: true, Empty: true} }))
	must(r.put("left", func(x *record) { *x = record{Placement: 900, Removed: true} }))
	must(r.Belong("one"))
	if x := r.record("notes"); x.Before || !x.Wanted {
		t.Fatalf("the same bond changed it: %+v", x)
	}
	must(r.Belong("two"))
	for range 2 {
		if x := r.record("notes"); !x.Before || x.Wanted || !x.Until.IsZero() {
			t.Fatalf("%+v", x)
		}
		if x := r.record("left"); !x.Before {
			t.Fatalf("its data is still there: %+v", x)
		}
		if _, ok := r.records()["gone"]; ok {
			t.Fatal("an app that is gone with its data holds a number")
		}
		if _, err := r.find("notes", 900); !errors.Is(err, run.ErrNotFound) {
			t.Fatal(err)
		}
		r = offline(t, dir)
	}
}

func TestThePlanOfAnAppIsTheOneThatRuns(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	for _, h := range []string{"old", "new"} {
		if err := r.f.putPlan(spec.Plan{App: "notes", Title: h}, h, nil); err != nil {
			t.Fatal(err)
		}
	}
	for want, x := range map[string]record{
		"old": {Placement: 2, Runs: "old", Next: "new"}, "new": {Placement: 2, Next: "new"},
		"": {Placement: 2, Next: "gone"}, "before": {Placement: 2, Runs: "old", Before: true}, "removed": {Placement: 2, Runs: "old", Removed: true},
	} {
		if err := r.put("notes", func(y *record) { *y = x }); err != nil {
			t.Fatal(err)
		}
		p, err := r.Plan(t.Context(), "notes")
		if want == "old" || want == "new" {
			if err != nil || p.Title != want {
				t.Errorf("%q: %+v %v", want, p, err)
			}
		} else if !errors.Is(err, run.ErrNotFound) {
			t.Errorf("%q: %+v %v", want, p, err)
		}
	}
}

func TestAListThatCannotBeReadIsKeptAndANewOneBegins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := filepath.Join(dir, "apps.json")
	if err := os.WriteFile(at, []byte(`{"apps": {"notes"`), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r := offline(t, dir)
		if !r.Known() || !r.kept.Broken || r.kept.Salt == "" || len(r.records()) != 0 {
			t.Fatalf("%+v", r.kept)
		}
		if err := r.Belong("one"); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(at + ".broken"); err != nil || string(b) != `{"apps": {"notes"` {
		t.Fatalf("%q %v", b, err)
	}
}

func TestAnOrderForATrialThatWaitedTooLongBeginsNone(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	now := time.Unix(1_800_000_000, 0)
	r.c.Now = func() time.Time { defer func() { now = now.Add(time.Minute) }(); return now }
	if err := r.put("notes", func(x *record) { *x = record{Placement: 1, Next: "h"} }); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(t.Context(), "notes", 1, time.Minute); !errors.Is(err, run.ErrNeeds) || r.record("notes").Wanted {
		t.Fatal(err)
	}
}

func TestTheAppsOfAMainMachineThatHelpsNowGoOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := offline(t, dir)
	if err := r.put("notes", func(x *record) { *x = record{Placement: 900, Next: "h", Runs: "h", Wanted: true} }); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Adopt(dir, "m_home"); err != nil {
			t.Fatal(err)
		}
	}
	r = offline(t, dir)
	if err := r.Belong("m_home"); err != nil {
		t.Fatal(err)
	}
	if x := r.record("notes"); x.Before || !x.Wanted || x.Placement != 900 {
		t.Fatalf("%+v", x)
	}
}
