package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/store/db"
)

// again is the folder of a server as its next start finds it.
func (p *popcan) again() string {
	p.t.Helper()
	to := p.backup()
	if err := os.CopyFS(filepath.Join(to, "machine"), os.DirFS(p.o.Dir)); err != nil {
		p.t.Fatal(err)
	}
	return to
}

func TestAServerNobodyJoinedMeetsNobody(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := built(t, n, mainAt, t.TempDir(), clock)
	defer func() { _ = p.Close() }()
	if Ordered(p.o.Dir) {
		t.Error("it gave orders")
	}
	from := time.Now()
	if replaced, err := p.Meet(t.Context(), time.Minute); replaced || err != nil || time.Since(from) > time.Second {
		t.Errorf("%v %v after %s", replaced, err, time.Since(from))
	}
}

func TestARestartWaitsForOneThatObeys(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	dir := p.again()
	_ = m.end()
	p.dark.Store(true)
	clock.Advance(2 * time.Second)
	q := built(t, n, otherAt, dir, clock)
	defer func() { _ = q.Close() }()
	if !Ordered(q.o.Dir) {
		t.Fatal("it never gave orders")
	}
	from := time.Now()
	if replaced, err := q.Meet(t.Context(), time.Second); replaced || err != nil || time.Since(from) < time.Second {
		t.Fatalf("%v %v after %s", replaced, err, time.Since(from))
	}
	m.goesTo(q)
	from = time.Now()
	if replaced, err := q.Meet(t.Context(), time.Minute); replaced || err != nil || time.Since(from) > 20*time.Second {
		t.Errorf("%v %v after %s", replaced, err, time.Since(from))
	}
}

func TestARestartWaitsForNobodyOnceAPlaceOutsideWasRead(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock, b := machinetest.NewNet(1), machinetest.NewClock(), newShelf()
	p := begin(t, n, mainAt, t.TempDir(), clock, at(b, oldHome))
	m := joined(t, n, p)
	until(t, "its own note is there", func() bool {
		clock.Advance(noteEvery)
		p.Kick()
		_, err := b.read(p)
		return err == nil
	})
	dir := p.again()
	_ = m.end()
	p.dark.Store(true)
	_ = p.Close()
	clock.Advance(2 * time.Second)

	disk := newShelf()
	disk.apart = false
	q := built(t, n, otherAt, dir, clock, at(disk, oldHome))
	from := time.Now()
	if replaced, err := q.Meet(ctx, 2*time.Second); replaced || err != nil || time.Since(from) < 2*time.Second {
		t.Errorf("a disk in this server ended it: %v %v after %s", replaced, err, time.Since(from))
	}
	_ = q.Close()
	q = built(t, n, thirdAt, dir, clock, at(b, oldHome))
	defer func() { _ = q.Close() }()
	if q.alone <= tellLostEvery {
		t.Errorf("a new server tells this one every %s, and it begins after %s", tellLostEvery, q.alone)
	}
	q.alone = 3 * time.Second
	from = time.Now()
	if replaced, err := q.Meet(ctx, time.Minute); replaced || err != nil || time.Since(from) < q.alone || time.Since(from) > 20*time.Second {
		t.Errorf("%v %v after %s", replaced, err, time.Since(from))
	}
}

func TestARestartLearnsOfALaterServerFromAHelper(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	lost := p.again()
	_ = m.end()
	p.dark.Store(true)
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, p.backup(), clock)
	if _, err := q.TakeOver(t.Context(), true, false); err != nil {
		t.Fatal(err)
	}
	m.goesTo(q)
	until(t, "the machine obeys the new one", func() bool { return q.taken().State == "taken" })
	_ = m.end()
	back := built(t, n, thirdAt, lost, clock)
	defer func() { _ = back.Close() }()
	m.goesTo(back)
	if replaced, err := back.Meet(t.Context(), time.Minute); !replaced || err != nil {
		t.Fatal(replaced, err)
	}
	if r, err := role.Read(back.o.Dir); err != nil || r.State != role.Replaced || r.Term != q.me().term {
		t.Errorf("%+v %v", r, err)
	}
}

func TestTheOwnerSaysItTwiceWhenAMachineObeysALaterServer(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	dir := p.backup()
	_ = m.end()
	clock.Advance(2 * time.Second)
	third := begin(t, n, otherAt, p.backup(), clock)
	if _, err := third.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	m.goesTo(third)
	until(t, "the machine obeys", func() bool { return third.taken().State == "taken" })
	_ = m.end()
	third.dark.Store(true)
	q := begin(t, n, thirdAt, dir, clock, func(o *Options) { o.BackupAt = p.me().term.Number })
	if got := q.taken().BackupAt; got != p.me().term.Number {
		t.Errorf("the backup is of %d", got)
	}
	m.goesTo(q)
	until(t, "it refuses", func() bool { s := q.taken(); return len(s.Machines) == 1 && s.Machines[0].State == "refuses" })
	if _, err := q.TakeOver(ctx, true, false); !errors.Is(err, machines.ErrLater) || !q.asking() {
		t.Fatal(err)
	}
	if _, err := q.TakeOver(ctx, true, true); err != nil || q.asking() {
		t.Error(err)
	}
}

func TestTheCommandNamesWhereThisServerIs(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	joined(t, n, p)
	q := begin(t, n, otherAt, p.backup(), clock, func(o *Options) {
		o.Comes = func(context.Context) string { return "http://192.0.2.9:8080/" }
	})
	if s := q.taken(); s.State != "asks" || s.Command != "sudo popcan-address http://192.0.2.9:8080" {
		t.Errorf("%+v", s)
	}
}

func TestOneThatOnlyDidNotObeyYetIsNotLeftBehind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, p.backup(), clock)
	m.goesTo(q)
	until(t, "it is here", func() bool { s := q.taken(); return len(s.Machines) == 1 && s.Machines[0].State == "here" })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) { delete(t.Obeys, m.id) }); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GoWithout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Get(ctx, m.id); err != nil {
		t.Error("a machine that is there was removed:", err)
	}
}

func TestAnAppThatIsBackIsAnswered(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	joined(t, n, p)
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		hash := strings.Repeat("a", 64)
		err := errors.Join(
			q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", Placement: 1, State: "stopped", Now: 1}),
			q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: hash, Plan: "{}", CreatedAt: 1}))
		_, err2 := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 1, ApprovedBy: "owner", App: "notes", Hash: hash})
		_, err3 := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: "Notes", ID: "notes"})
		return errors.Join(err, err2, err3)
	})
	var after atomic.Int32
	q := begin(t, n, otherAt, dir, clock, func(o *Options) { o.Taken = func(context.Context) { after.Add(1) } })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	until(t, "what comes after the owner's word", func() bool { return after.Load() == 1 })
	answer := func() string {
		s := q.taken()
		i := slices.IndexFunc(s.Things, func(f machines.MainFinding) bool { return f.ID == "notes" })
		if i < 0 || s.Things[i].Fate != fateMissing {
			t.Fatalf("%+v", s.Things)
		}
		return s.Things[i].Answer
	}
	if got := answer(); got != "" {
		t.Fatalf("%q", got)
	}
	if _, err := q.st.DB.ExecContext(ctx, "UPDATE server_apps SET placement = 2 WHERE id = 'notes'"); err != nil {
		t.Fatal(err)
	}
	if got := answer(); got != answerTake {
		t.Errorf("%q", got)
	}
	if _, err := q.AnswerFinding(ctx, q.me().id, kindApp, "notes", false); !errors.Is(err, machines.ErrNoWay) {
		t.Error("an app that is back was left:", err)
	}
	if _, err := q.AnswerFinding(ctx, q.me().id, kindApp, "notes", true); err != nil {
		t.Error(err)
	}
}

func TestAnUnknownAppShowsWhatItMayDo(t *testing.T) {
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
	dir := p.backup()
	plan := runtest.Bench{Image: testImage}.Plan("made", "1")
	putApp(t, apps, plan, 1)
	q := begin(t, n, otherAt, dir, clock)
	m.goesTo(q)
	until(t, "the app is found", func() bool { return fateOf(q.taken(), kindApp, "made") == fateUnknown })
	got, err := q.FoundApp(ctx, m.id, "made")
	if err != nil || got.Title != plan.Title || !slices.Equal(got.Images, []string{"docker.io/example/web:1"}) || !reflect.DeepEqual(got.Wishes, plan.Wishes()) {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := q.FoundApp(ctx, m.id, "none"); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
}

// cutOff loses the first answer on its way.
type cutOff struct{ lost atomic.Bool }

func (c *cutOff) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.URL.Path != wire.NewerPath || res.StatusCode != http.StatusOK || c.lost.Swap(true) {
		return res, err
	}
	_ = res.Body.Close()
	return nil, io.ErrUnexpectedEOF
}

func TestAReplacedServerAnswersAgainWhenItsAnswerWasLost(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	clock.Advance(2 * time.Second)
	way := &cutOff{}
	q := begin(t, n, otherAt, p.backup(), clock, func(o *Options) { o.HTTP = &http.Client{Transport: way} })
	if _, err := q.TakeOver(t.Context(), true, false); err != nil {
		t.Fatal(err)
	}
	until(t, "the answer is lost", func() bool { return way.lost.Load() && p.newer.Load() })
	if q.taken().Heard {
		t.Fatal("it was heard without an answer")
	}
	if tellLostEvery > 20*time.Second {
		t.Fatalf("it asks again only after %s", tellLostEvery)
	}
	clock.Advance(tellLostEvery)
	until(t, "the second answer", func() bool { return q.taken().Heard })
}

func TestATargetHasAnAddressWithoutAName(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	var name atomic.Pointer[string]
	p := begin(t, n, mainAt, t.TempDir(), clock, func(o *Options) {
		was := o.Addresses
		o.Addresses = func(ctx context.Context) wire.Addresses {
			if at := name.Load(); at != nil {
				return wire.Addresses{Panel: *at}
			}
			return was(ctx)
		}
	})
	m := joined(t, n, p)
	panel := func() string {
		t.Helper()
		all, err := p.MainTargets(ctx, 1<<20, false)
		i := slices.IndexFunc(all, func(x machines.MainTarget) bool { return x.Machine == m.id })
		if err != nil || i < 0 {
			t.Fatalf("%+v %v", all, err)
		}
		return all[i].Panel
	}
	if got := panel(); got != "http://198.51.100.2:8080" {
		t.Errorf("%q", got)
	}
	at, _ := url.Parse(p.panel.URL)
	named := "http://" + strings.Replace(at.Host, "127.0.0.1", "localhost", 1)
	name.Store(&named)
	if got := panel(); got != "" {
		t.Errorf("a name stays: %q", got)
	}
}
