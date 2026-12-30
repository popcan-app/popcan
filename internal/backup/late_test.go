package backup

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhenAThingIsLate(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 12, 1, 18, 0, 5, 0, time.UTC)
	day, hour := 24*time.Hour, time.Hour
	at := func(d time.Duration) int64 { return from.Add(d).Unix() }
	for name, x := range map[string]struct {
		plan string
		off  []offTime
		want time.Duration
	}{
		"a day":                      {"0 18 * * *", nil, 2*day + lateGrace},
		"a week":                     {planWeekly, nil, 14*day + lateGrace},
		"off before":                 {"0 18 * * *", []offTime{{at(-9 * day), at(-hour)}}, 2*day + lateGrace},
		"a night off":                {"0 18 * * *", []offTime{{at(4 * hour), at(14 * hour)}}, 2*day + lateGrace + 10*hour},
		"every night off":            {"0 18 * * *", []offTime{{at(4 * hour), at(14 * hour)}, {at(28 * hour), at(38 * hour)}}, 2*day + lateGrace + 20*hour},
		"three weeks off":            {"0 18 * * *", []offTime{{at(4 * hour), at(21 * day)}}, 23*day + lateGrace},
		"three days off with a week": {planWeekly, []offTime{{at(day), at(4 * day)}}, 17*day + lateGrace},
	} {
		if got := lateAt(x.plan, from, x.off).Sub(from); got.Round(time.Minute) != x.want {
			t.Errorf("%s: %v, not %v", name, got, x.want)
		}
	}
	if !lateAt("no plan", from, nil).IsZero() {
		t.Error("late without a plan")
	}
}

type lateRig struct {
	*rig
	calls []bool
	late  []string
}

func (r *lateRig) passes(d time.Duration) {
	r.t.Helper()
	for end := r.c.t.Add(d); r.c.t.Before(end); {
		r.c.t = r.c.t.Add(30 * time.Minute)
		r.looks()
	}
}

func (r *lateRig) looks() {
	r.t.Helper()
	if err := r.watchLate(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

func lates(t *testing.T, kept map[string]KeptThing) *lateRig {
	t.Helper()
	r := &lateRig{rig: rigged(t)}
	r.SetKept(func(context.Context) (map[string]KeptThing, error) {
		out := map[string]KeptThing{}
		for k, v := range kept {
			out[k] = v
		}
		return out, nil
	})
	r.o.Late = func(_ context.Context, late []LateThing, again bool) error {
		r.calls, r.late = append(r.calls, again), nil
		for _, x := range late {
			r.late = append(r.late, x.Thing+x.Name)
		}
		return nil
	}
	r.looks()
	return r
}

func TestEverythingLateIsOneMessageAtMostOnceADay(t *testing.T) {
	t.Parallel()
	app, shared := ThingOfApp("immich"), ThingOfApp(spec.SharedOf(""))
	r := lates(t, map[string]KeptThing{app: {Name: "Immich"}, ThingPhone: {}, shared: {}})
	r.passes(36 * time.Hour)
	if len(r.calls) != 0 {
		t.Fatalf("too early: %v", r.late)
	}
	r.passes(24 * time.Hour)
	if !slices.Equal(r.calls, []bool{true}) || !slices.Equal(r.late, []string{"popcan", "appImmich"}) {
		t.Fatalf("%v %v", r.calls, r.late)
	}
	c, err := r.Copied(t.Context())
	if err != nil || c.Things != 3 || c.Copied != 0 || len(c.Late) != 2 {
		t.Fatalf("what is off, or the phone, is late: %+v %v", c, err)
	}
	r.passes(25 * time.Hour)
	if !slices.Equal(r.calls, []bool{true, true}) {
		t.Fatalf("not once a day: %v", r.calls)
	}
	if err := r.SetAppPlan(t.Context(), "immich", presetOff, nil); err != nil {
		t.Fatal(err)
	}
	r.looks()
	if !slices.Equal(r.calls, []bool{true, true, false}) || !slices.Equal(r.late, []string{"popcan"}) {
		t.Fatalf("%v %v", r.calls, r.late)
	}
	r.made()
	r.looks()
	if len(r.calls) != 4 || len(r.late) != 0 {
		t.Fatalf("the message stays after a backup: %v %v", r.calls, r.late)
	}
	if err := r.SetAppPlan(t.Context(), "immich", presetLight, nil); err != nil {
		t.Fatal(err)
	}
	r.passes(24 * time.Hour)
	if len(r.calls) != 4 {
		t.Fatalf("late as soon as its plan is on: %v", r.late)
	}
}

func TestAfterTheServerWasOffNothingIsLateAtOnce(t *testing.T) {
	t.Parallel()
	r := lates(t, nil)
	r.passes(10 * time.Hour)
	r.c.t = r.c.t.Add(30 * 24 * time.Hour)
	r.looks()
	r.passes(24 * time.Hour)
	if len(r.calls) != 0 {
		t.Fatalf("late after a month off: %v", r.late)
	}
	r.passes(36 * time.Hour)
	if len(r.calls) != 1 {
		t.Fatalf("never late again: %v", r.calls)
	}
}

func TestSharedFoldersInNoBackupAreNamedOnce(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	here, there := spec.SharedOf(""), spec.SharedOf("m_abcdefghijklmnop")
	var said [][]string
	ask := func(folders map[string][]string) {
		t.Helper()
		if err := r.Unkept(t.Context(), folders, func(names []string) error { said = append(said, names); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SetAppPlan(t.Context(), there, presetOff, nil); err != nil {
		t.Fatal(err)
	}
	all := map[string][]string{here: {"photos", "media", "photos"}, there: {"books"}}
	ask(all)
	ask(all)
	all[here] = append(all[here], "music")
	ask(all)
	if err := r.SetAppPlan(t.Context(), here, presetLight, nil); err != nil {
		t.Fatal(err)
	}
	all[here] = append(all[here], "films")
	ask(all)
	if len(said) != 2 || !slices.Equal(said[0], []string{"media", "photos"}) || !slices.Equal(said[1], []string{"music"}) {
		t.Fatalf("%q", said)
	}
}
