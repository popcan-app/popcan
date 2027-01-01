package handover

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	home  = "m_homehomehomehome"
	attic = "m_atticatticattica"
)

func TestPopcanMovesAndGoesBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	if got := w.moves(attic); got != "done " {
		t.Fatal(got, w.says())
	}
	w.moved(home, attic)
	if got := w.moves(home); got != "done " {
		t.Fatal(got, w.says())
	}
	w.moved(attic, home)
}

// cuts runs a story once, and then again with the power cut at each of its points, or at some, with three kinds of disks
// and once for all machines.
func cuts(t *testing.T, story func(t *testing.T, w *world), some ...string) {
	first := newWorld(t)
	first.start()
	story(t, first)
	first.mu.Lock()
	points := slices.Clone(first.trace)
	first.mu.Unlock()
	for _, x := range some {
		if !slices.ContainsFunc(points, func(p string) bool { return strings.HasSuffix(p, " "+x) }) {
			t.Fatal("the story never came to", x, points)
		}
	}
	for _, p := range points {
		box, point, _ := strings.Cut(p, " ")
		if len(some) > 0 && !slices.Contains(some, point) {
			continue
		}
		for _, c := range []cut{{how: nothing}, {how: names}, {how: bytes}, {how: names, all: true}} {
			c.box, c.point = box, point
			t.Run(fmt.Sprintf("%s, %s, all=%t", p, c.how, c.all), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t)
				w.dies(&c)
				w.start()
				story(t, w)
				w.mu.Lock()
				defer w.mu.Unlock()
				if w.plan != nil {
					t.Error("the power was never cut")
				}
			})
		}
	}
}

// arrives moves Popcan, again when a move was undone.
func arrives(t *testing.T, w *world) {
	t.Helper()
	arrived(t, w, w.moves(attic))
}

func arrived(t *testing.T, w *world, got string) {
	t.Helper()
	for range 3 {
		if got == "done " {
			break
		}
		if b := w.boss(); b == nil || b.id != home {
			t.Fatal("a move that was undone left another main server:", got, w.says())
		}
		got = w.moves(attic)
	}
	if got != "done " {
		t.Fatal(got, w.says())
	}
	w.moved(home, attic)
}

func TestNoPointOfAMoveIsLost(t *testing.T) {
	t.Parallel()
	cuts(t, arrives)
}

func TestNoPointOfAMoveThatIsUndoneIsLost(t *testing.T) {
	t.Parallel()
	for name, story := range map[string]struct {
		set  func(*world)
		code string
		at   []string
	}{
		"the copy does not open":   {func(w *world) { w.refuse = true }, "back invalid", []string{"go on", "note freeze", "drop"}},
		"the copy broke afterward": {func(w *world) { w.spoil = true }, "back data", []string{"begin", "told", "take back"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cuts(t, func(t *testing.T, w *world) {
				w.mu.Lock()
				story.set(w)
				calm := w.plan == nil
				w.mu.Unlock()
				got := w.moves(attic)
				if calm && got != story.code {
					t.Error(got, w.trace)
				}
				arrived(t, w, got)
			}, story.at...)
		})
	}
}

func TestTheOldServerForgets(t *testing.T) {
	t.Parallel()
	cuts(t, func(t *testing.T, w *world) {
		arrives(t, w)
		old := w.boxes[home]
		w.until("the end of the old data", func() bool {
			err := machines.ErrState
			w.ask(func(_ *box, m *Mover) { err = m.Clear(w.ctx) })
			return err == nil
		})
		w.until("a helper like any other", func() bool { return !old.wished() })
		r, err := role.Read(old.machine())
		if err != nil || r.State != role.Waits || r.Code != codeCleared {
			t.Error(r, err)
		}
		for _, name := range []string{database, "vault.key", "machine/main.key", "machine/term.json", "machine/move.json", "skills", "notes"} {
			if _, err := os.Lstat(filepath.Join(old.data, name)); !os.IsNotExist(err) {
				t.Error("still there:", name, err)
			}
		}
		if _, err := os.Stat(filepath.Join(old.data, "backups", "area")); err != nil {
			t.Error(err)
		}
		if err := TakeBack(old.machine(), old.data, time.Now()); !errors.Is(err, ErrNothing) {
			t.Error("a server without data became the main one", err)
		}
	}, "clear")
}

func TestALostAnswerDoesNotEndAMove(t *testing.T) {
	t.Parallel()
	for _, k := range []wire.Kind{wire.MainGround, wire.MainFetch, wire.MainBegin, wire.MainDrop} {
		t.Run(string(k), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.deaf, w.refuse = k, k == wire.MainDrop
			w.start()
			arrives(t, w)
			if w.mu.Lock(); w.deaf != "" {
				t.Error("no answer was lost")
			}
			w.mu.Unlock()
		})
	}
}

func TestAnOrderToBeginThatCameLateIsRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := machinetest.NewKey(t)
	const job, other = "sjob_aaaaaaaaaaaaaaaa", "sjob_bbbbbbbbbbbbbbbb"
	s := &Successor{Data: dir, Dir: filepath.Join(dir, "machine"), Wishes: filepath.Join(dir, "host"), Server: true, Digest: func(context.Context) (string, error) { return digest, nil }}
	if s.Side() != nil {
		t.Error("a machine says something of a role it never had")
	}
	sum := strings.Repeat("0a", 32)
	begin := wire.MainBegins{Job: job, Sum: sum, Term: key.Prove(5, attic), Was: home, Key: machinetest.NewKey(t).Public(), Address: netip.MustParseAddr("10.77.0.2")}
	ctx := t.Context()
	if err := s.Ground(ctx, wire.MainGrounds{Job: job, Digest: "sha256:" + sum}); !errors.Is(err, wire.ErrProtocol) {
		t.Error("another image:", err)
	}
	must(t, s.Ground(ctx, wire.MainGrounds{Job: job, Digest: digest}))
	came := came{Job: job, Sum: sum}
	must(t, writeNote(filepath.Join(s.Dir, cameFile), came))
	s.Server = false
	if err := s.Begin(ctx, begin); !errors.Is(err, devices.ErrState) {
		t.Error("it begins without the ports of a server:", err)
	}
	s.Server = true
	must(t, s.Drop(ctx, wire.MainDrops{Job: job}))
	must(t, writeNote(filepath.Join(s.Dir, cameFile), came))
	if err := s.Begin(ctx, begin); !errors.Is(err, devices.ErrState) {
		t.Error("it begins after its promise:", err)
	}
	if err := s.Ground(ctx, wire.MainGrounds{Job: job, Digest: digest}); !errors.Is(err, devices.ErrState) {
		t.Error("a dropped job came back:", err)
	}
	must(t, s.Ground(ctx, wire.MainGrounds{Job: other, Digest: digest}))
	came.Job, begin.Job = other, other
	must(t, writeNote(filepath.Join(s.Dir, cameFile), came))
	must(t, s.Drop(ctx, wire.MainDrops{Job: job}))
	must(t, s.Begin(ctx, begin))
	must(t, s.Begin(ctx, begin))
	if err := s.Drop(ctx, wire.MainDrops{Job: other}); !errors.Is(err, devices.ErrState) {
		t.Error("a server that began gave its word that it did not:", err)
	}
	if err := s.Clear(ctx); !errors.Is(err, devices.ErrState) {
		t.Error("a server that begins deleted its data:", err)
	}
}

func TestTheOwnerTakesTheRoleBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	old := w.boxes[home]
	if err := TakeBack(old.machine(), old.data, time.Now()); !errors.Is(err, ErrNothing) {
		t.Fatal(err)
	}
	arrives(t, w)
	w.boxes[attic].end()
	must(t, os.RemoveAll(filepath.Join(w.boxes[attic].data, "machine")))
	must(t, os.RemoveAll(filepath.Join(w.boxes[attic].data, "host")))
	w.boxes[attic].born = false
	var before wire.Term
	must(t, readNote(filepath.Join(old.machine(), "term.json"), &before))
	was, err := role.Read(old.machine())
	must(t, err)
	must(t, TakeBack(old.machine(), old.data, time.Now()))
	w.until("the old server as the main one", func() bool { b := w.boss(); return b != nil && b.id == home })
	var now wire.Term
	must(t, readNote(filepath.Join(old.machine(), "term.json"), &now))
	if now.Number <= was.Term.Number || now.Number <= before.Number || !w.key.Proves(now) {
		t.Errorf("the helpers will not obey it: %+v after %+v", now, was.Term)
	}
	w.until("the third machine", func() bool {
		b := w.boxes["m_shedshedshedshed"]
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.term == now.Number
	})
	since := time.Now()
	w.until("the end of the job it still had", func() bool { j := w.job(); return j != nil && j.Status == statusBack })
	if took := time.Since(since); took > quickly.away/2 {
		t.Errorf("a server that is away held up every order for %v", took)
	}
}

func TestWhatGoesAlong(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"popcan.db": true, "popcan.db-wal": true, "popcan.db-shm": false, "skills": true, "a name of tomorrow": true, "machine": false, "host": false,
		"restore": false, "restore.aside": false, "backups": false, "shelf": false, Coming: false, Gone: false, "phone": false,
	} {
		if goes(name) != want {
			t.Error(name)
		}
	}
	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "a", "empty"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "a", "b"), []byte("x"), 0o600))
	must(t, os.Symlink("/etc/passwd", filepath.Join(dir, "a", "link")))
	list, err := tree(t.Context(), dir)
	if err != nil || len(list) != 3 || !list[1].Folder && !list[2].Folder {
		t.Fatal(list, err)
	}
	must(t, wire.MainList{Files: list}.Check())
}

func TestAServerThatStoodTooLongGoesOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := machinetest.NewKey(t)
	const job = "sjob_aaaaaaaaaaaaaaaa"
	must(t, put(filepath.Join(dir, "main.key"), []byte(key.Open())))
	since := time.Now()
	for name, x := range map[string]struct {
		now  time.Time
		off  error
		p    plan
		code string
	}{
		"late":            {since.Add(StandsFor), nil, plan{Job: job}, codeLate},
		"another plan":    {since, nil, plan{Job: "sjob_bbbbbbbbbbbbbbbb"}, codeInterrupted},
		"cannot turn off": {since.Add(StandsFor - 20*time.Millisecond), machines.ErrState, plan{Job: job}, codeLate},
	} {
		must(t, writePlan(dir, x.p))
		must(t, role.Change(dir, role.Role{State: role.Frozen, Job: job}, false, since))
		o := &Old{Data: dir, Dir: dir, Now: func() time.Time { return x.now }, pause: time.Millisecond, Off: func(context.Context) error { return x.off }, open: func(plan) (standing, error) {
			t.Error(name, "asks the other server")
			return nil, machines.ErrState
		}}
		must(t, o.Freeze(t.Context()))
		r, err := role.Read(dir)
		p, perr := readPlan(dir)
		if err != nil || perr != nil || !r.Orders() || p.Code != x.code {
			t.Errorf("%s: %+v %q %v %v", name, r, p.Code, err, perr)
		}
	}
}

func TestACopyThatIsGoneIsNoReasonToTakeOldData(t *testing.T) {
	t.Parallel()
	key := machinetest.NewKey(t)
	const job = "sjob_aaaaaaaaaaaaaaaa"
	data := t.TempDir()
	dir := filepath.Join(data, "machine")
	term := key.Prove(5, attic)
	must(t, os.WriteFile(filepath.Join(data, database), []byte("of an earlier time"), 0o600))
	must(t, role.Change(dir, role.Role{State: role.Waits, Job: job}, false, time.Now()))
	must(t, role.Change(dir, role.Role{State: role.Begun, Job: job, Term: term}, false, time.Now()))
	must(t, writeNote(filepath.Join(dir, beginFile), wire.MainBegins{Job: job, Term: term, Was: home, Key: key.Public(), Address: netip.MustParseAddr("10.77.0.2")}))
	must(t, Place(t.Context(), data, dir, filepath.Join(data, "host"), time.Now()))
	if r, err := role.Read(dir); err != nil || r.State != role.Waits || r.Code != codeData {
		t.Fatal("the server began with old data:", r, err)
	}
}

func TestTheRoleComesBackWhenTheCopyWasLost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := machinetest.NewKey(t)
	const job = "sjob_aaaaaaaaaaaaaaaa"
	s := &Successor{Data: dir, Dir: filepath.Join(dir, "machine"), Wishes: filepath.Join(dir, "host"), Server: true, Digest: func(context.Context) (string, error) { return digest, nil }}
	must(t, s.Ground(t.Context(), wire.MainGrounds{Job: job, Digest: digest}))
	if err := s.Begin(t.Context(), wire.MainBegins{Job: job, Sum: strings.Repeat("0a", 32), Term: key.Prove(5, attic)}); !errors.Is(err, devices.ErrState) {
		t.Error("it begins without the data:", err)
	}
	if side := s.Side(); side == nil || side.State != string(role.Waits) || side.Code != codeData {
		t.Errorf("the old server would wait for good: %+v", side)
	}
}

func TestAFullDiskDoesNotKeepAServerStill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	must(t, role.Change(dir, role.Role{State: role.Frozen, Job: "j"}, false, time.Now().Add(-StandsFor)))
	must(t, os.MkdirAll(filepath.Join(dir, planFile, "in the way"), 0o700))
	o := &Old{Data: dir, Dir: dir}
	must(t, o.Freeze(t.Context()))
	if r, err := role.Read(dir); err != nil || !r.Orders() {
		t.Error(r, err)
	}
}

func TestTheOwnerTakesTheRoleBackAfterAWayBackThatFailed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	arrives(t, w)
	w.mu.Lock()
	w.refuse = true
	w.mu.Unlock()
	if got := w.moves(home); got != "back invalid" {
		t.Fatal(got)
	}
	w.boxes[attic].end()
	old := w.boxes[home]
	if r, err := role.Read(old.machine()); err != nil || r.State != role.Waits {
		t.Fatal(r, err)
	}
	must(t, TakeBack(old.machine(), old.data, time.Now()))
	if r, err := role.Read(old.machine()); err != nil || !r.Orders() {
		t.Error(r, err)
	}
	must(t, role.Change(old.machine(), role.Role{State: role.Waits, Code: codeCleared}, false, time.Now()))
	if err := TakeBack(old.machine(), old.data, time.Now()); !errors.Is(err, ErrNothing) {
		t.Error("half of the data was taken for all of it:", err)
	}
}

func TestFilesKeepTheirTime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := time.Unix(1_700_000_000, 0)
	must(t, os.Chtimes(filepath.Join(w.boxes[home].data, "skills/a/skill.md"), at, at))
	w.start()
	arrives(t, w)
	if i, err := os.Stat(filepath.Join(w.boxes[attic].data, "skills/a/skill.md")); err != nil || !i.ModTime().Equal(at) {
		t.Error(i, err)
	}
}

func TestTheOldServerLooksAtTheAddressThatGoesAlong(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := machinetest.NewKey(t)
	const job, name = "sjob_aaaaaaaaaaaaaaaa", "https://popcan.example.com"
	must(t, put(filepath.Join(dir, "main.key"), []byte(key.Open())))
	must(t, role.Change(dir, role.Role{State: role.Frozen, Job: job}, false, time.Now()))
	own, err := newOwn()
	must(t, err)
	found := wire.Addresses{Panel: "http://10.0.0.2:8080", UDP: []string{"10.0.0.2:20001"}}
	o := &Old{Data: dir, Dir: dir}
	must(t, o.give(plan{Job: job, Own: own, Data: Data{Was: home, To: attic, Address: "10.77.0.2", Panel: name, Term: key.Prove(5, home)}}, wire.MainCopied{Addresses: found}))
	var b bond
	must(t, readNote(filepath.Join(dir, "main.json"), &b))
	if r, err := role.Read(dir); err != nil || r.Panel != name || b.Joined.Panel != name || b.Last.Panel != found.Panel {
		t.Errorf("%+v %+v %v", r, b, err)
	}
}

func TestTheCopyStaysWhileTheRoleCannotBeWritten(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	data := t.TempDir()
	dir, copied := filepath.Join(data, "machine"), filepath.Join(data, Coming, "notes")
	must(t, os.MkdirAll(filepath.Dir(copied), 0o700))
	must(t, os.WriteFile(copied, []byte("all there is"), 0o600))
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { must(t, os.Chmod(dir, 0o700)) })
	if spoiled(data, dir, role.Role{State: role.Begun, Job: "j"}, time.Now()) == nil {
		t.Fatal("the role was written")
	}
	if _, err := os.Stat(copied); err != nil {
		t.Error(err)
	}
}

func TestAMachineThatLosesItsPowerWhileItsContainerChangesHasOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	b := w.boxes["m_shedshedshedshed"]
	t.Cleanup(b.end)
	b.boot(false)
	hold := make(chan struct{})
	b.mu.Lock()
	ctx := b.ctx
	b.works.Go(func() { <-hold })
	b.mu.Unlock()
	must(t, errors.Join(role.Change(b.machine(), role.Role{State: role.Waits, Job: "j"}, false, time.Now()), helper.WishRole(b.wishes(), true)))
	<-ctx.Done()
	lost := make(chan struct{})
	go func() {
		defer close(lost)
		var on sync.WaitGroup
		on.Add(1)
		b.cut(names, &on)
	}()
	time.Sleep(20 * time.Millisecond)
	close(hold)
	<-lost
	w.until("the container of a server", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.succ != nil && b.succ.Server
	})
	if n := b.lives.Load(); n != 1 {
		t.Errorf("%d containers run", n)
	}
}

func TestNoMachineIsBackBeforeAllLostTheirPower(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	first, last := w.boxes["m_atticatticattica"], w.boxes["m_shedshedshedshed"]
	w.until("the first start of both", func() bool { return first.lives.Load() == 1 && last.lives.Load() == 1 })
	hold := make(chan struct{})
	last.mu.Lock()
	last.works.Go(func() { <-hold })
	last.mu.Unlock()
	var on sync.WaitGroup
	on.Add(2)
	go first.cut(names, &on)
	go last.cut(names, &on)
	w.until("the end of the first machine", func() bool { return first.lives.Load() == 0 })
	time.Sleep(20 * time.Millisecond)
	if first.lives.Load() != 0 {
		t.Error("one machine was back while another one still ran")
	}
	close(hold)
	w.until("both machines", func() bool { return first.lives.Load() == 1 && last.lives.Load() == 1 })
}
