package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// backup is a folder with the database and the Stash of now, without what is this machine's own.
func (p *popcan) backup() string {
	p.t.Helper()
	if err := p.st.Flush(); err != nil {
		p.t.Fatal(err)
	}
	to := p.t.TempDir()
	if _, err := p.st.DB.ExecContext(p.t.Context(), "VACUUM INTO ?", filepath.Join(to, "popcan.db")); err != nil {
		p.t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(p.dir, "stash.key"))
	if err == nil {
		err = os.WriteFile(filepath.Join(to, "stash.key"), b, 0o600)
	}
	if err != nil {
		p.t.Fatal(err)
	}
	return to
}

// edit changes a backup before a server begins with it.
func edit(t *testing.T, dir string, f func(q *db.Queries) error) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(dir, "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(f(st.Q), st.Flush(), st.Close()); err != nil {
		t.Fatal(err)
	}
}

// goesTo makes a machine find another server.
func (m *machine) goesTo(p *popcan) {
	m.t.Helper()
	if m.plain == nil {
		m.plain = m.open
	}
	open := m.plain
	m.open = func(ctx context.Context, l helper.Line) (helper.Tunnel, error) {
		l.Addresses = p.addresses(ctx)
		return open(ctx, l)
	}
	m.run()
}

func (p *popcan) taken() machines.MainTaking {
	p.t.Helper()
	s, err := p.Taking(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func fateOf(s machines.MainTaking, kind, id string) string {
	for _, f := range s.Things {
		if f.Kind == kind && f.ID == id {
			return f.Fate
		}
	}
	return ""
}

func putApp(t *testing.T, apps *apptest.Fake, p spec.Plan, placement int64) string {
	t.Helper()
	ctx := t.Context()
	for _, err := range []error{apps.Pull(ctx, []spec.Image{p.Services[0].Image}, nil), apps.Prepare(ctx, run.Slot{Plan: p, Placement: placement}), apps.Start(ctx, p.App, placement, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h, err := spec.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func runsApp(t *testing.T, apps *apptest.Fake, app string) bool {
	t.Helper()
	all, err := apps.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(a run.AppState) bool { return a.App == app })
	if i < 0 {
		t.Fatalf("%s is gone", app)
	}
	return all[i].State == run.Healthy
}

var testImage = spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}

func TestAServerFromABackupTakesOverWhatRuns(t *testing.T) {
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
	m.run()
	until(t, "the machine works", func() bool { return p.server(m.id).State == machines.Works })
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	if err := p.placed.Start(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	data, err := m.phone.DataID(ctx, fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	plan := func(app, version string) spec.Plan { return runtest.Bench{Image: testImage}.Plan(app, version) }
	known := putApp(t, apps, plan("known", "1"), 1)
	putApp(t, apps, plan("changed", "2"), 1)
	made := putApp(t, apps, plan("made", "1"), 4)
	_ = m.end()
	term := p.me().term

	// The phone and two apps are as in the backup. One changed since, one was made since, one was on the lost server.
	dir := p.backup()
	at, err := p.st.Q.PhonePlaced(ctx, fleet.PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	edit(t, dir, func(q *db.Queries) error {
		app := func(id, machine, hash string) error {
			err := errors.Join(
				q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: id, Title: id, Machine: machine, Placement: 1, State: "stopped", Now: 1}),
				q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: id, Hash: hash, Plan: "{}", CreatedAt: 1}))
			_, err2 := q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 1, ApprovedBy: "owner", App: id, Hash: hash})
			_, err3 := q.ServerAppPlanSwitch(ctx, db.ServerAppPlanSwitchParams{Plan: hash, Title: id, ID: id})
			return errors.Join(err, err2, err3)
		}
		return errors.Join(app("known", m.id, known), app("changed", m.id, strings.Repeat("a", 64)), app("lost", "", strings.Repeat("b", 64)),
			q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: data, ID: fleet.PhoneID}))
	})
	// Only the hand of the owner decides, also when the first server is dark.
	p.dark.Store(true)
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, dir, clock)
	m.goesTo(q)
	until(t, "the machine shows what it has", func() bool { return fateOf(q.taken(), kindApp, "made") == fateUnknown })
	s := q.taken()
	if s.State != "asks" || s.Machine != q.me().id || !strings.HasPrefix(s.Command, "sudo popcan-address "+q.panel.URL) || len(s.Machines) != 1 || s.Machines[0].State != "here" {
		t.Fatalf("%+v", s)
	}
	for id, want := range map[string]string{"known": fateKnown, "changed": fateNewer, "made": fateUnknown, "lost": fateMissing} {
		if got := fateOf(s, kindApp, id); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
	if got := fateOf(s, kindPhone, fleet.PhoneID); got != fateKnown {
		t.Errorf("the phone is %q, placed %+v", got, at)
	}
	far, err := q.Apps(ctx, m.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := far.Stop(ctx, "known", 1); !errors.Is(err, run.ErrUnavailable) {
		t.Errorf("an order before the owner's word: %v", err)
	}
	phone, free, err := q.PhoneAt(ctx, m.id, at.Placement)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = free() }()
	if err := phone.Stop(ctx, fleet.PhoneID); !errors.Is(err, wire.ErrAway) {
		t.Errorf("the phone was ordered before the owner's word: %v", err)
	}
	if _, err := q.placed.Get(ctx, fleet.PhoneID); !errors.Is(err, wire.ErrAway) {
		t.Errorf("the phone is not held: %v", err)
	}
	if _, err := q.NewCode(ctx); !errors.Is(err, machines.ErrTaking) {
		t.Errorf("a new machine joins a server that does not order: %v", err)
	}
	if _, err := q.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrTaking) {
		t.Errorf("the machine was told to leave: %v", err)
	}
	if targets, err := q.Targets(ctx); err != nil || len(targets) != 0 {
		t.Errorf("a phone may be stopped as an old one: %+v %v", targets, err)
	}
	if facts, err := q.farFor(m.id).phone.Facts(ctx); err != nil || facts.Term != term {
		t.Errorf("the machine heard an order: %+v %v", facts.Term, err)
	}
	if _, err := q.TakeOver(ctx, false, false); !errors.Is(err, machines.ErrWord) {
		t.Error(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "made", true); !errors.Is(err, machines.ErrTaking) {
		t.Error(err)
	}

	if s, err = q.TakeOver(ctx, true, false); err != nil || s.State != "takes" || q.me().term.Number <= term.Number {
		t.Fatalf("%+v %v", s, err)
	}
	until(t, "the machine obeys", func() bool { return q.taken().State == "taken" })
	row, err := q.st.Q.GetDevice(ctx, fleet.PhoneID)
	if err != nil || row.State != string(devices.Running) {
		t.Errorf("the phone that runs would be stopped: %+v %v", row, err)
	}
	if d, err := q.placed.Get(ctx, fleet.PhoneID); err != nil || d.State != devices.Running {
		t.Errorf("%+v %v", d, err)
	}
	if a, err := q.st.Q.ServerAppGet(ctx, "known"); err != nil || a.Wanted != 1 || !q.appsOn.Load() {
		t.Errorf("an app that runs would be turned off: %+v %v", a, err)
	}
	for id, want := range map[string]bool{"known": false, "changed": true, "made": true, "lost": false, "new": false} {
		if got := q.Held(ctx, kindApp, id); got != want {
			t.Errorf("%s is held: %v", id, got)
		}
	}
	if m, err := q.st.Q.MachineMain(ctx); err != nil || m.Way != "loss" || m.TellUntil == 0 {
		t.Errorf("%+v %v", m, err)
	}
	if _, err := q.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrUsed) {
		t.Errorf("a machine with an app nobody decided about was removed: %v", err)
	}

	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "made", false); err != nil || runsApp(t, apps, "made") || !apps.HasData("made") {
		t.Fatalf("left is off with its data: %v", err)
	}
	if next, err := q.st.Q.ServerAppPlacementNext(ctx, "made"); err != nil || next <= 4 {
		t.Errorf("a new app of this name begins at %d: %v", next, err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "made", true); err != nil {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "changed", false); err != nil || runsApp(t, apps, "changed") || !apps.HasData("changed") {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "known", false); !errors.Is(err, machines.ErrNoWay) {
		t.Error(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "none", true); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
	if len(q.adopted) != 2 || q.adopted[0].App != "made" || q.adopted[0].Machine != m.id || q.adopted[0].Placement != 4 || q.adopted[0].Plan == nil || q.adopted[1].Plan != nil {
		t.Errorf("%+v", q.adopted)
	} else if h, err := spec.Hash(*q.adopted[0].Plan); err != nil || h != made {
		t.Errorf("%s %v", h, err)
	}
	if q.Held(ctx, kindApp, "made") || !runsApp(t, apps, "known") {
		t.Error("something is still held, or was turned off")
	}
}

func TestAPhoneNobodyKnowsWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	for _, take := range []bool{true, false} {
		ctx := t.Context()
		n, clock := machinetest.NewNet(1), machinetest.NewClock()
		p := begin(t, n, mainAt, t.TempDir(), clock)
		m := joined(t, n, p)
		dir := p.backup()
		if _, err := p.PlacePhone(ctx, m.id); err != nil {
			t.Fatal(err)
		}
		p.make()
		if err := p.placed.Start(ctx, fleet.PhoneID); err != nil {
			t.Fatal(err)
		}
		at := p.where().Placement
		_ = m.end()
		clock.Advance(2 * time.Second)
		q := begin(t, n, otherAt, dir, clock)
		if _, err := q.TakeOver(ctx, true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := q.placed.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); !errors.Is(err, wire.ErrAway) {
			t.Fatalf("a second phone while a machine is still away: %v", err)
		}
		m.goesTo(q)
		until(t, "the phone is found", func() bool { return q.Held(ctx, kindPhone, fleet.PhoneID) && q.taken().State == "taken" })
		if got := fateOf(q.taken(), kindPhone, fleet.PhoneID); got != fateUnknown {
			t.Fatalf("%q", got)
		}
		if targets, err := q.Targets(ctx); err != nil || slices.ContainsFunc(targets, func(x machines.PhoneTarget) bool { return x.Machine == m.id }) {
			t.Errorf("it would be stopped as an old one: %+v %v", targets, err)
		}
		if _, err := q.placed.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); !errors.Is(err, wire.ErrAway) {
			t.Fatalf("a second phone: %v", err)
		}
		if _, err := q.AnswerFinding(ctx, m.id, kindPhone, fleet.PhoneID, take); err != nil {
			t.Fatal(err)
		}
		d, err := m.phone.Get(ctx, fleet.PhoneID)
		if err != nil || (d.State == devices.Running) != take {
			t.Errorf("take %v: %+v %v", take, d, err)
		}
		row, err := q.st.Q.GetDevice(ctx, fleet.PhoneID)
		if err != nil || (row.Machine == m.id && row.DataID != "" && row.Placement == at) != take {
			t.Errorf("take %v: %+v %v", take, row, err)
		}
		if !take && row.PlacedLast < at {
			t.Errorf("a new phone would have a number that machine knows: %+v", row)
		}
		if q.Held(ctx, kindPhone, fleet.PhoneID) {
			t.Error("the phone is still held")
		}
	}
}

func TestComparing(t *testing.T) {
	t.Parallel()
	b := &taking{Phone: thing{ID: "phone", Machine: "", Placement: 3, Is: "d1", Sides: map[string]oldSide{"m_b": {Placement: 2}}}, Apps: []thing{
		{ID: "a", Machine: "m_a", Placement: 2, Is: "p1", Sides: map[string]oldSide{"m_b": {Placement: 1}}},
	}}
	phone := func(data string, placement int64) wire.Held {
		return wire.Held{Phones: []wire.HeldPhone{{ID: "phone", Data: data, Placement: placement, State: devices.Stopped}}}
	}
	app := func(plan string, placement int64) wire.Held {
		return wire.Held{Apps: []wire.HeldApp{{App: "a", Plan: plan, Placement: placement, State: run.Healthy}}}
	}
	for name, c := range map[string]struct {
		machine string
		held    wire.Held
		want    string
	}{
		"as in the backup":                      {"m_a", app("p1", 2), fateKnown},
		"another plan":                          {"m_a", app("p2", 2), fateNewer},
		"came back after a move":                {"m_a", app("p1", 4), fateNewer},
		"the old side the backup knows":         {"m_b", app("p1", 1), fateOlder},
		"moved there after the backup":          {"m_b", app("p1", 3), fateElsewhere},
		"moved where nothing was":               {"m_c", app("p1", 3), fateElsewhere},
		"the phone moved off the lost server":   {"m_a", phone("d1", 4), fateElsewhere},
		"the old side of a phone that was lost": {"m_b", phone("d1", 2), fateElsewhere},
	} {
		got := ""
		half := c.held
		half.Phones = slices.Clone(half.Phones)
		for i := range half.Phones {
			half.Phones[i].Half = true
		}
		if list := b.compare(c.machine, half, "phone"); len(half.Phones) > 0 && len(list) > 0 {
			t.Errorf("%s: a copy that was not finished is offered as a phone", name)
		}
		if list := b.compare(c.machine, c.held, "phone"); len(list) > 0 {
			got = list[0].Fate
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestAMachineThatComesLateDoesNotHaveWhatWasTakenElsewhere(t *testing.T) {
	t.Parallel()
	b := &taking{
		Phone: thing{ID: "phone", Machine: "m_a", Placement: 3, Is: "d1"}, Apps: []thing{{ID: "a", Machine: "m_a", Placement: 2, Is: "p1"}},
		Compared: map[string][]finding{"m_b": {{Kind: kindPhone, ID: "phone", Fate: fateElsewhere, Answer: answerTake}, {Kind: kindApp, ID: "a", Fate: fateElsewhere, Answer: answerTake}}},
	}
	late := wire.Held{
		Phones: []wire.HeldPhone{{ID: "phone", Data: "d1", Placement: 3, State: devices.Running}},
		Apps:   []wire.HeldApp{{App: "a", Plan: "p1", Placement: 2, State: run.Healthy}},
	}
	list := b.compare("m_a", late, "phone")
	if len(list) != 2 || !list[0].Owes || !list[1].Owes || list[0].Answer != answerLeave || list[1].Answer != answerLeave {
		t.Errorf("two would run: %+v", list)
	}
}

func TestAnAppOnAMachineThatComesLateIsTurnedOffWhenAnotherWasTaken(t *testing.T) {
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
	m.run()
	until(t, "the machine works", func() bool { return p.server(m.id).State == machines.Works })
	putApp(t, apps, runtest.Bench{Image: testImage}.Plan("notes", "1"), 2)
	_ = m.end()
	dir := p.backup()
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, dir, clock)
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) {
		t.Compared["m_another"] = []finding{{Kind: kindApp, ID: "notes", Fate: fateElsewhere, Answer: answerTake, Placement: 3}}
	}); err != nil {
		t.Fatal(err)
	}
	m.goesTo(q)
	until(t, "the late one is off", func() bool { return q.taken().State == "taken" && !runsApp(t, apps, "notes") })
	if !apps.HasData("notes") || q.Held(ctx, kindApp, "notes") {
		t.Error("its data is gone, or the one that was taken waits")
	}
	until(t, "that is written down", func() bool { t, _ := q.took(); return !t.Compared[m.id][0].Owes })
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "notes", true); err != nil {
		t.Errorf("there is no way to take it instead: %v", err)
	}
}

func TestThePhoneThatIsTakenIsTheOnlyOneThatRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	dir := p.backup()
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	if err := p.placed.Start(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	_ = m.end()
	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, dir, clock)
	if _, err := q.here.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: token}); err != nil {
		t.Fatal(err)
	}
	if err := q.here.Start(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	m.goesTo(q)
	until(t, "the phone is found", func() bool { return q.taken().State == "taken" })
	if _, err := q.AnswerFinding(ctx, m.id, kindPhone, fleet.PhoneID, true); err != nil {
		t.Fatal(err)
	}
	here, err := q.here.Get(ctx, fleet.PhoneID)
	there, err2 := m.phone.Get(ctx, fleet.PhoneID)
	if err != nil || err2 != nil || here.State != devices.Stopped || there.State != devices.Running {
		t.Errorf("here %+v, there %+v: %v %v", here, there, err, err2)
	}
}

func TestAMachineCannotUseUpTheNumbers(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	q := begin(t, n, otherAt, p.backup(), clock)
	if _, err := q.TakeOver(t.Context(), true, false); err != nil {
		t.Fatal(err)
	}
	f := q.farFor(m.id)
	f.mu.Lock()
	f.said.Facts.Held = &wire.Held{Phones: []wire.HeldPhone{}, Apps: []wire.HeldApp{{App: "a", Placement: math.MaxInt64}}}
	f.mu.Unlock()
	if q.admit(t.Context(), f) || q.termFor(m.id) != (wire.Term{}) {
		t.Error("the next placement would be no number")
	}
}

func (p *popcan) hears(n wire.Newer) (int, wire.HeardNewer) {
	p.t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := http.Post(p.panel.URL+wire.NewerPath, "application/json", bytes.NewReader(b))
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var h wire.HeardNewer
	_ = wire.Decode(res.Body, wire.MaxMessage, &h)
	return res.StatusCode, h
}

func TestTheLostServerThatComesBackHearsOfTheNewOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	dir := p.backup()
	p.dark.Store(true)
	me := p.me()
	for name, bad := range map[string]wire.Newer{
		"its own term":  me.key.SayNewer(me.term, "https://new.example.com"),
		"an older term": me.key.SayNewer(me.key.Prove(me.term.Number-1, me.id), "https://new.example.com"),
		"another key":   machinetest.NewKey(t).SayNewer(machinetest.NewKey(t).Prove(1<<60, me.id), "https://new.example.com"),
		"another panel": func() wire.Newer {
			n := me.key.SayNewer(me.key.Prove(1<<60, me.id), "https://new.example.com")
			n.Panel = "https://thief.example.com"
			return n
		}(),
	} {
		p.dark.Store(false)
		if got, _ := p.hears(bad); got != http.StatusNotFound || p.newer.Load() {
			t.Fatalf("%s: %d", name, got)
		}
		p.dark.Store(true)
	}

	clock.Advance(2 * time.Second)
	q := begin(t, n, otherAt, dir, clock)
	if at := q.taken().Lost; !slices.Equal(at, []string{p.panel.URL}) {
		t.Fatalf("the backup does not say where the lost server was: %q", at)
	}
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if q.taken().Heard || p.newer.Load() {
		t.Fatal("a server that does not answer heard of it")
	}
	p.dark.Store(false)
	clock.Advance(tellLostEvery)
	until(t, "the lost one gives up", func() bool { return p.ended.Load() && q.taken().Heard })
	r, err := role.Read(p.o.Dir)
	if err != nil || r.State != role.Replaced || r.Term != q.me().term || r.Panel != q.panel.URL {
		t.Errorf("%+v %v", r, err)
	}
	if got, h := p.hears(q.me().key.SayNewer(q.me().term, q.panel.URL)); got != http.StatusOK || !q.me().key.WasHeard(q.me().key.SayNewer(q.me().term, q.panel.URL), h) {
		t.Errorf("an answer that was lost does not come again: %d", got)
	}
	if q.newer.Load() || q.ended.Load() {
		t.Error("the new one gave up")
	}
}

func TestAStrangerAtTheOldAddressIsNotBelieved(t *testing.T) {
	t.Parallel()
	key := machinetest.NewKey(t)
	n := key.SayNewer(key.Prove(7, "m_aaaaaaaaaaaaaaaa"), "https://new.example.com")
	for name, body := range map[string]string{"nothing": "", "a guess": `{"proof":"abc"}`, "an echo": `{"proof":"` + n.Proof + `"}`} {
		client := &http.Client{Transport: answers(body)}
		if err := sayNewer(t.Context(), client, key, "https://old.example.com", n); err == nil {
			t.Errorf("%s was taken for the lost server", name)
		}
	}
}

type answers string

func (a answers) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(a))), Header: http.Header{}}, nil
}

func TestABackupWithoutTheKeyOpensNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	joined(t, n, p)
	dir := p.backup()
	if err := os.Remove(filepath.Join(dir, "stash.key")); err != nil {
		t.Fatal(err)
	}
	q := begin(t, n, otherAt, dir, clock)
	if _, err := q.TakeOver(ctx, true, false); err == nil {
		t.Error("a thief took over")
	}
	if _, err := q.GoWithout(ctx); err == nil {
		t.Error("a thief removed the machines")
	}
	if _, err := os.Stat(q.termFile()); !errors.Is(err, os.ErrNotExist) || q.line.Load() != nil || !q.Held(ctx, kindPhone, fleet.PhoneID) {
		t.Errorf("the tunnel is open or there is a term: %v", err)
	}
}

func TestAPowerCutBetweenTheWordAndTheTermAsksAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	joined(t, n, p)
	dir := p.backup()
	q := begin(t, n, otherAt, dir, clock)
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	was, _ := q.took()
	// The state came to the disk and the term did not.
	if err := os.Remove(q.termFile()); err != nil {
		t.Fatal(err)
	}
	if err := q.readTaking(ctx); err != nil {
		t.Fatal(err)
	}
	is, asks := q.took()
	if !asks || is.BackupAt != was.BackupAt || !slices.Equal(is.Machines, was.Machines) || !q.Held(ctx, kindPhone, fleet.PhoneID) {
		t.Errorf("%+v, was %+v", is, was)
	}
	if _, err := q.TakeOver(ctx, true, false); err != nil || q.asking() {
		t.Error(err)
	}
}

func TestAMachineThatFollowsAThirdServerMakesThisOneAskAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	q := begin(t, n, otherAt, p.backup(), clock)
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if q.termFor(m.id) != (wire.Term{}) || q.termFor("m_another") != q.me().term {
		t.Error("a machine is ordered before it said what it has")
	}
	next := q.me().key.Prove(q.me().term.Number+5, q.me().id)
	q.believe(ctx, q.farFor(m.id), next)
	if !q.asking() || q.newer.Load() || q.me().term != (wire.Term{}) {
		t.Fatal("it goes on, or it gave up at once")
	}
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) { t.Compared[m.id], t.Obeys[m.id] = []finding{}, true }); err != nil {
		t.Fatal(err)
	}
	if q.termFor(m.id) != q.me().term {
		t.Error("a machine that was compared gets no orders")
	}
	q.believe(ctx, q.farFor(m.id), q.me().key.Prove(q.me().term.Number+5, q.me().id))
	if r, err := role.Read(q.o.Dir); err != nil || r.State != role.Replaced || !q.newer.Load() {
		t.Errorf("one that obeyed names a newer server: %+v %v", r, err)
	}
	if q.termFor(m.id) != (wire.Term{}) {
		t.Error("a server that was replaced still orders until it ends")
	}
}

func TestGoingOnWithoutTheOthers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	q := begin(t, n, otherAt, p.backup(), clock)
	s, err := q.GoWithout(ctx)
	if err != nil || s.State != "left" || q.Held(ctx, kindPhone, fleet.PhoneID) || q.me().term.Number == 0 {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := q.Get(ctx, m.id); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
	if _, err := q.GoWithout(ctx); !errors.Is(err, machines.ErrNoWay) {
		t.Error(err)
	}
}

func TestTheOtherServerIsToldOnceAtTwoAddresses(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	var came sync.WaitGroup
	came.Add(2)
	panels := []string{}
	for range 2 {
		at := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var said wire.Newer
			_ = wire.Decode(r.Body, wire.MaxMessage, &said)
			came.Done()
			came.Wait()
			_ = json.NewEncoder(w).Encode(p.me().key.HearNewer(said))
		}))
		defer at.Close()
		panels = append(panels, at.URL)
	}
	b, err := json.Marshal(handover.Other{Machine: "m_gone", Panels: panels, Until: clock.Now().Add(time.Hour).Unix()})
	if err := errors.Join(err, os.MkdirAll(p.o.Dir, 0o700), os.WriteFile(filepath.Join(p.o.Dir, "other.json"), b, 0o600)); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	told := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.told)
	}
	until(t, "the word", func() bool { return told() > 0 })
	time.Sleep(200 * time.Millisecond)
	if _, tells := handover.TellOther(p.o.Dir, clock.Now()); tells || told() != 1 {
		t.Error("it was told of twice, or is still looked for", tells, told())
	}
}

func TestTheOwnerHearsOnceWhichAppsHaveNoCopy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	copies := map[string]string{"notes": "none", "wiki": "looks", "photos": "none"}
	var told []string
	q := built(t, n, mainAt, t.TempDir(), clock, func(o *Options) {
		o.CopyOf = func(_ context.Context, app string) (string, int64, error) { return copies[app], 7, nil }
		o.Tell = func(_ context.Context, _, text string) { told = append(told, text) }
		o.Stores = func(context.Context) ([]machines.MainStore, error) {
			return []machines.MainStore{{ID: "usb", Name: "USB", Trouble: "locked"}}, nil
		}
	})
	t.Cleanup(func() { _ = q.Close() })
	q.taking = &taking{Apps: []thing{{ID: "notes", Title: "Notes"}, {ID: "wiki", Title: "Wiki"}, {ID: "photos", Title: "Photos"}}, Missing: map[string]string{"app:notes": answerTake, "app:wiki": answerTake, "app:photos": answerLeave}}
	if s := q.taken(); len(s.Stores) != 1 || s.Stores[0].Trouble != "locked" || !slices.ContainsFunc(s.Things, func(f machines.MainFinding) bool { return f.ID == "wiki" && f.Copy == "looks" }) {
		t.Errorf("%+v", s)
	}
	q.tellNoCopy(ctx)
	if len(told) != 0 {
		t.Fatal("before every backup was read:", told)
	}
	copies["wiki"] = "has"
	q.tellNoCopy(ctx)
	q.tellNoCopy(ctx)
	if len(told) != 1 || !strings.Contains(told[0], "Notes") || strings.Contains(told[0], "Wiki") || strings.Contains(told[0], "Photos") {
		t.Error(told)
	}
}
