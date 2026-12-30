package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/store/db"
)

func rowOf(ctx context.Context, q *db.Queries, id, machine string, placement int64) error {
	hash := strings.Repeat("b", 64)
	err := errors.Join(
		q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: id, Title: strings.ToUpper(id[:1]) + id[1:], Machine: machine, Placement: placement, State: "stopped", Now: 1}),
		q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: id, Hash: hash, Plan: "{}", CreatedAt: 1}))
	_, err2 := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 1, ApprovedBy: "owner", App: id, Hash: hash})
	_, err3 := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: strings.ToUpper(id[:1]) + id[1:], ID: id})
	return errors.Join(err, err2, err3)
}

func thingOf(s machines.MainTaking, machine, id string) (f machines.MainFinding) {
	if i := slices.IndexFunc(s.Things, func(f machines.MainFinding) bool { return f.ID == id && f.Machine == machine }); i >= 0 {
		f = s.Things[i]
	}
	return f
}

// TestWhatAnAppLeftBehindDoesNotUndoTheAnswer has an app that moved to the lost server, and the machine it came from arrives
// after the owner ordered the app back.
func TestWhatAnAppLeftBehindDoesNotUndoTheAnswer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := newMachine(t, n)
	apps := &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 1 << 30, Disk: 2 << 30}
	m.apps = apps
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"notes", "wiki"} {
		putApp(t, apps, runtest.Bench{Image: testImage}.Plan(app, "1"), 1)
		if err := apps.Stop(ctx, app, 1); err != nil {
			t.Fatal(err)
		}
	}
	dir := p.backup()
	left, due := clock.Now().Add(-48*time.Hour).Unix(), clock.Now().Add(time.Hour).Unix()
	edit(t, dir, func(q *db.Queries) error {
		way := func(app string) error {
			return q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_" + app, Thing: "app:" + app, Kind: "move", Machine: m.id, Placement: 1, LeftAt: left, DeleteAt: due})
		}
		return errors.Join(rowOf(ctx, q, "notes", "", 2), rowOf(ctx, q, "wiki", "", 2), way("notes"), way("wiki"))
	})
	p.dark.Store(true)
	var mu sync.Mutex
	asked := []string{}
	at := atomic.Pointer[int64]{}
	copied := left + 3600
	at.Store(&copied)
	q := begin(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", *at.Load(), nil }
		o.Bring = func(context.Context, string, bool) (string, string, error) { return "comes", "", nil }
		o.Missing = func(_ context.Context, _, id string, back bool) error {
			if back {
				mu.Lock()
				defer mu.Unlock()
				asked = append(asked, id)
			}
			return nil
		}
	})
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	me := q.me().id
	if _, err := q.AnswerFinding(ctx, me, kindApp, "notes", true); err != nil {
		t.Fatal(err)
	}
	m.goesTo(q)
	until(t, "the machine obeys", func() bool { return q.taken().State == "taken" })
	s := q.taken()
	if f := thingOf(s, me, "notes"); f.Fate != fateMissing || f.Answer != answerTake || f.At != left+3600 {
		t.Errorf("the answer is forgotten: %+v", f)
	}
	if f := thingOf(s, m.id, "notes"); f.Fate != fateOlder || f.At != left || f.Answer != "" {
		t.Errorf("%+v", f)
	}
	mu.Lock()
	brought := slices.Clone(asked)
	mu.Unlock()
	if q.Held(ctx, kindApp, "notes") || !slices.Equal(brought, []string{"notes"}) {
		t.Error("the app is held, or its copy was not asked for", brought)
	}
	ways, err := q.st.Q.WaysBackOf(ctx, "app:wiki")
	if err != nil || len(ways) != 1 || ways[0].DeleteAt < clock.Now().Add(20*24*time.Hour).Unix() {
		t.Errorf("what may be the last of it goes soon: %+v %v", ways, err)
	}

	before := left - 3600
	at.Store(&before)
	if s, err := q.BringApps(ctx); err != nil || q.Brings("wiki") || thingOf(s, me, "wiki").Answer != "" {
		t.Errorf("a copy older than what was left behind comes back unasked: %+v %v", thingOf(s, me, "wiki"), err)
	}
	if _, err := q.st.DB.ExecContext(ctx, "UPDATE server_apps SET placement = 3 WHERE id = 'notes'"); err != nil {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "wiki", true); err != nil {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "notes", true); err != nil {
		t.Error("what was left behind is on offer no more once the copy is back:", err)
	}
	if len(q.adopted) != 2 || !q.adopted[1].Off || q.adopted[0].Runs || q.adopted[1].Runs || q.adopted[0].App != "wiki" || q.adopted[0].Machine != m.id || thingOf(q.taken(), me, "wiki").ID != "" {
		t.Errorf("%+v", q.adopted)
	}
}

func TestEveryAppComesBackAfterTheOther(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "files", m.id, 2), rowOf(ctx, q, "films", "", 1), rowOf(ctx, q, "notes", m.id, 1), rowOf(ctx, q, "songs", m.id, 1), rowOf(ctx, q, "wiki", "", 1))
	})
	at := map[string]string{"films": "none", "notes": "waits"}
	var under []string
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.HTTP = nil
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", 7, nil }
		o.Bring = func(_ context.Context, app string, ordered bool) (string, string, error) {
			if is := at[app]; is != "" {
				return is, "", nil
			}
			if ordered && app == "songs" {
				return "failed", "disk", nil
			}
			if ordered {
				return "back", "", nil
			}
			under = append(under, app)
			return "comes", "", nil
		}
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.BringApps(ctx); !errors.Is(err, machines.ErrTaking) {
		t.Error(err)
	}
	s, err := q.GoWithout(ctx)
	if err != nil || s.State != "left" || len(s.Things) != 5 {
		t.Fatalf("%+v %v", s, err)
	}
	if q.appsOn.Load() {
		t.Fatal("server apps are on already")
	}
	for _, app := range []string{"files", "notes", "songs"} {
		if r, err := q.st.Q.ServerAppGet(ctx, app); err != nil || r.Machine != "" {
			t.Errorf("%s waits on a server that is gone: %+v %v", app, r, err)
		}
	}
	if s, err = q.AnswerFinding(ctx, q.me().id, kindApp, "films", false); err != nil || thingOf(s, q.me().id, "films").Answer != answerLeave {
		t.Fatalf("an app cannot be left out: %+v %v", s, err)
	}
	if s, err = q.AnswerFinding(ctx, q.me().id, kindApp, "films", true); err != nil {
		t.Fatal(err)
	}
	if s, err = q.BringApps(ctx); err != nil || !q.appsOn.Load() || thingOf(s, q.me().id, "wiki").Back != "waits" || !q.Brings("wiki") {
		t.Fatalf("%+v %v", s, err)
	}
	pass := func() {
		q.bringNext(ctx)
		for q.bringing.Load() {
			time.Sleep(time.Millisecond)
		}
	}
	for i := range 3 {
		pass()
		if len(under) != i+1 {
			t.Fatalf("after %d passes: %q", i+1, under)
		}
	}
	pass()
	if said := q.said(); len(said) != 0 {
		t.Fatal("one still waits:", said)
	}
	at["notes"] = "back"
	pass()
	pass()
	want := map[string]string{"files": "back", "films": "none", "notes": "back", "songs": "failed", "wiki": "back"}
	for _, f := range q.taken().Things {
		if f.Back != want[f.ID] || f.ID == "songs" && f.Code != "disk" {
			t.Errorf("%+v", f)
		}
	}
	q.mu.Lock()
	if len(q.bodies) != 1 || !strings.Contains(q.bodies[0], "Here already: “Notes”") || strings.Contains(strings.Split(q.bodies[0], "\n")[0], "Notes") {
		t.Errorf("%q", q.bodies)
	}
	q.mu.Unlock()
	if s, err = q.BringApps(ctx); err != nil || !q.Brings("songs") {
		t.Errorf("what failed is not tried again: %+v %v", s, err)
	}
}

func TestWhereTheLostServerMayBe(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	q := built(t, n, mainAt, t.TempDir(), clock, func(o *Options) {
		o.Home = func(context.Context) string { return "http://192.0.2.41:8080" }
		o.Addresses = func(context.Context) wire.Addresses { return wire.Addresses{Panel: "https://panel.example.com/"} }
	})
	t.Cleanup(func() { _ = q.Close() })
	got := q.lostAt(ctx, &taking{Lost: []string{"http://192.0.2.41:8080"}, Named: []string{"http://192.0.2.41:8080/", "http://192.0.2.40:8080/x", "ftp://192.0.2.9", "http://192.0.2.40:8080"}})
	if !slices.Equal(got, []string{"http://192.0.2.40:8080"}) {
		t.Errorf("%q", got)
	}
	if _, err := q.up(ctx); err != nil {
		t.Fatal(err)
	}
	q.noteAddresses(ctx)
	if at, err := q.st.Q.MachineSelfAddresses(ctx); err != nil || at != `["https://panel.example.com","http://192.0.2.41:8080"]` {
		t.Error(at, err)
	}
}

func TestATermAfterALossIsHigherAlsoWithASlowClock(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	if _, err := p.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	was := p.me().term.Number
	q := begin(t, n, otherAt, p.backup(), clock, func(o *Options) {
		o.Restored = true
		o.BackupAt = was + 60
		o.Now = func() time.Time { return time.Unix(was-3600, 0) }
	})
	if s, err := q.Taking(t.Context()); err != nil || s.State != "left" && s.State != "none" {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := q.List(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := q.me().term.Number; got <= was {
		t.Errorf("the lost server would not believe %d after %d", got, was)
	}
}

// TestAnAppWaitsForTheServerThatMayHaveANewerOne has the button pressed before the other server came.
func TestAnAppWaitsForTheServerThatMayHaveANewerOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := newMachine(t, n)
	apps := &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 1 << 30, Disk: 2 << 30}
	m.apps = apps
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"notes", "songs"} {
		putApp(t, apps, runtest.Bench{Image: testImage}.Plan(app, "1"), 1)
		if err := apps.Stop(ctx, app, 1); err != nil {
			t.Fatal(err)
		}
	}
	dir := p.backup()
	left, due := clock.Now().Add(-time.Hour).Unix(), clock.Now().Add(time.Hour).Unix()
	edit(t, dir, func(q *db.Queries) error {
		way := func(app string) error {
			return q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_" + app, Thing: "app:" + app, Kind: "move", Machine: m.id, Placement: 1, LeftAt: left, DeleteAt: due})
		}
		return errors.Join(rowOf(ctx, q, "notes", "", 2), rowOf(ctx, q, "songs", "", 2), rowOf(ctx, q, "wiki", "", 1), way("notes"), way("songs"))
	})
	p.dark.Store(true)
	var mu sync.Mutex
	asked := []string{}
	q := begin(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(_ context.Context, app string) (string, int64, error) {
			if app == "songs" {
				return "has", left + 60, nil
			}
			return "has", left - 60, nil
		}
		o.Bring = func(_ context.Context, app string, ordered bool) (string, string, error) {
			mu.Lock()
			defer mu.Unlock()
			if !ordered {
				asked = append(asked, app)
				return "comes", "", nil
			}
			return "back", "", nil
		}
	})
	brought := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	me := q.me().id
	if _, err := q.BringApps(ctx); err != nil {
		t.Fatal(err)
	}
	q.round(ctx)
	// Nothing is known of an older side of wiki, but it may have moved there after the backup.
	for _, app := range []string{"notes", "songs", "wiki"} {
		if f := thingOf(q.taken(), me, app); f.Back != bringWaits || f.Code != codeSide || f.Answer != "" {
			t.Errorf("nobody says that %s waits for the other server: %+v", app, f)
		}
	}
	if got := brought(); len(got) != 0 {
		t.Fatalf("a copy came in silence: %q", got)
	}
	m.goesTo(q)
	until(t, "the copies come that are not older", func() bool {
		return thingOf(q.taken(), me, "songs").Back == bringBack && thingOf(q.taken(), me, "wiki").Back == bringBack
	})
	until(t, "the owner has to choose", func() bool { f := thingOf(q.taken(), me, "notes"); return f.Back == "" && f.Answer == "" })
	if got := slices.Sorted(slices.Values(brought())); !slices.Equal(got, []string{"songs", "wiki"}) {
		t.Errorf("%q", got)
	}
	if s := q.taken(); thingOf(s, m.id, "notes").Fate != fateOlder || q.Brings("notes") {
		t.Errorf("%+v", s.Things)
	}
	until(t, "the owner hears of it", func() bool { return slices.Contains(q.said(), "An app waits for your choice") })
}

func TestAnAppComesFromItsCopyOnTheOwnersWordAlsoBeforeTheOtherServerCame(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "notes", "", 2), q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_notes", Thing: "app:notes", Kind: "move", Machine: m.id, Placement: 1, LeftAt: 5, DeleteAt: 1 << 40}))
	})
	var words []string
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", 7, nil }
		o.Bring = func(context.Context, string, bool) (string, string, error) { return "comes", "", nil }
		o.Missing = func(_ context.Context, _, id string, back bool) error {
			if back {
				words = append(words, id)
			}
			return nil
		}
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if s, err := q.BringApps(ctx); err != nil || thingOf(s, q.me().id, "notes").Code != codeSide {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := q.AnswerFinding(ctx, q.me().id, kindApp, "notes", true); err != nil || thingOf(s, q.me().id, "notes").Answer != answerTake || !slices.Equal(words, []string{"notes"}) || q.Brings("notes") {
		t.Errorf("%+v %q %v", s, words, err)
	}
}

// TestThePhoneStaysOnThePageUntilItRuns goes on without the others, which hid it before.
func TestThePhoneStaysOnThePageUntilItRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	_ = joined(t, n, p)
	dir := p.backup()
	p.dark.Store(true)
	edit(t, dir, func(q *db.Queries) error {
		return q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: "d1", ID: fleet.PhoneID})
	})
	asked := 0
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.Missing = func(_ context.Context, kind, _ string, back bool) error {
			if kind == kindPhone && back {
				asked++
			}
			return nil
		}
	})
	t.Cleanup(func() { _ = q.Close() })
	s, err := q.GoWithout(ctx)
	if err != nil || s.State != "left" || thingOf(s, q.me().id, fleet.PhoneID).Fate != fateMissing {
		t.Fatalf("the phone is not named: %+v %v", s, err)
	}
	if s, err = q.AnswerFinding(ctx, q.me().id, kindPhone, fleet.PhoneID, true); err != nil || asked != 1 || thingOf(s, q.me().id, fleet.PhoneID).Back != bringComes {
		t.Fatalf("%+v %v", s, err)
	}
	q.round(ctx)
	if thingOf(q.taken(), q.me().id, fleet.PhoneID).ID == "" {
		t.Fatal("it is gone from the page before it runs")
	}
	if err := q.st.Q.SetDeviceState(ctx, db.SetDeviceStateParams{State: "running", ID: fleet.PhoneID}); err != nil {
		t.Fatal(err)
	}
	q.round(ctx)
	if f := thingOf(q.taken(), q.me().id, fleet.PhoneID); f.ID != "" {
		t.Errorf("%+v", f)
	}
}
