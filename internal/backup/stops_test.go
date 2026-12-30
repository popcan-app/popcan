package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
)

// cutAt runs do and stops the whole server for good at the nth of its steps. It answers the step, or "" when do ended.
func (r *rig) cutAt(n int, do func(*rig)) string {
	at, over := make(chan string, 1), make(chan struct{})
	step := func(name string) {
		if n--; n == 0 {
			at <- name
			select {}
		}
	}
	r.Popcan.step = step
	old := *r
	go func() {
		defer close(over)
		do(&old)
	}()
	select {
	case name := <-at:
		return name
	case <-over:
		return ""
	}
}

type stopCase struct {
	name string
	// steps is how many stops there are at least.
	steps int
	do    func(t *testing.T, r *rig, first OwnBackup)
	after func(t *testing.T, r *rig, first OwnBackup, old keyState)
}

func (r *rig) number(want string) {
	r.t.Helper()
	if _, err := r.st.DB.ExecContext(r.t.Context(), "INSERT INTO settings (key, value, updated_at) VALUES ('server.name', ?, 1) ON CONFLICT (key) DO UPDATE SET value = excluded.value", want); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) numbered() string {
	r.t.Helper()
	var v string
	if err := r.st.DB.QueryRowContext(r.t.Context(), "SELECT value FROM settings WHERE key = 'server.name'").Scan(&v); err != nil {
		r.t.Fatal(err)
	}
	return v
}

var stopCases = []stopCase{
	{"a backup", 4, func(t *testing.T, r *rig, _ OwnBackup) {
		_, _ = r.CreateNow(t.Context())
		r.pumped()
	}, func(t *testing.T, r *rig, first OwnBackup, _ keyState) {
		for id, it := range r.items() {
			if it.Status == itemDone && len(it.Places) != 2 || it.Status != itemDone && it.Status != itemFailed {
				t.Errorf("%s: %+v", id, it)
			}
			for _, p := range it.Places {
				if p.State != spotDone {
					t.Errorf("%s: %+v", id, p)
				}
			}
		}
	}},
	{"a deletion", 2, func(t *testing.T, r *rig, first OwnBackup) {
		it, err := r.CreateNow(t.Context())
		if err != nil {
			return
		}
		if _, err := r.Delete(t.Context(), it.ID); err != nil {
			return
		}
		r.pumped()
	}, func(t *testing.T, r *rig, first OwnBackup, _ keyState) {
		for id, it := range r.items() {
			if it.Status == itemDeleting {
				t.Errorf("%s: %+v", id, it)
			}
		}
	}},
	{"a change of the key", 8, func(t *testing.T, r *rig, _ OwnBackup) {
		_, _ = r.ChangeKey(t.Context())
		r.pumped()
	}, func(t *testing.T, r *rig, _ OwnBackup, old keyState) {
		if k := r.keyNow(); k.Key == old.Key || len(k.Old) != 0 {
			t.Error("the change did not end")
		}
		for _, a := range []string{places.Here, r.other()} {
			x := r.area(a)
			x.Key = old.secret()
			if _, err := r.fake.Keys(t.Context(), x); !errors.Is(err, engine.ErrKey) {
				t.Errorf("%s still opens with the old key: %v", a, err)
			}
		}
	}},
	{"starting over", 8, func(t *testing.T, r *rig, _ OwnBackup) {
		_, _ = r.StartOver(t.Context(), false)
		r.pumped()
		r.pumped()
	}, func(t *testing.T, r *rig, first OwnBackup, old keyState) {
		k := r.keyNow()
		if k.Key == old.Key || len(k.Old) != 0 || k.Over {
			t.Error("starting over did not end")
		}
		if r.items()[first.ID].ID != "" {
			t.Error("an earlier backup is left")
		}
		if n, err := r.q.BackupItemsCount(t.Context(), ThingPopcan); err != nil || n.N == 0 {
			t.Errorf("no new backup: %v", err)
		}
	}},
	{"a restore", 9, func(t *testing.T, r *rig, first OwnBackup) {
		if _, err := r.Restore(t.Context(), first.ID, ""); err == nil {
			r.svc.Wait()
		}
	}, func(t *testing.T, r *rig, first OwnBackup, _ keyState) {
		st, err := r.Status(t.Context())
		if err != nil || st.LastRestore == nil || st.Pending != "" || st.Restoring != nil {
			t.Fatalf("%+v %v", st, err)
		}
		want := "after"
		if st.LastRestore.Error == "" {
			want = "before"
		} else if st.LastRestore.Error != TroubleInterrupted {
			t.Errorf("%+v", st.LastRestore)
		}
		if got := r.numbered(); got != want {
			t.Errorf("the server is %q, want %q", got, want)
		}
		if there(r.svc.staging()) || there(filepath.Join(r.data, dirPart)) {
			t.Error("a staging is left")
		}
	}},
	{"a new place", 1, func(t *testing.T, r *rig, _ OwnBackup) {
		put(t, filepath.Join(r.disks, "third", "x"), "x")
		_, _ = r.SavePlace(t.Context(), "", BackupPlaceInput{Kind: "disk", Name: "third", Folder: "third"})
		r.pumped()
	}, func(*testing.T, *rig, OwnBackup, keyState) {}},
	{"a removed place", 1, func(t *testing.T, r *rig, _ OwnBackup) { _ = r.RemovePlace(t.Context(), r.other()) }, func(t *testing.T, r *rig, _ OwnBackup, _ keyState) {
		if all, err := r.areas(t.Context()); err != nil || len(all) != 1 && len(r.book.List()) == 1 {
			t.Errorf("%+v %v", all, err)
		}
	}},
}

func (r *rig) other() string {
	for _, p := range r.book.List() {
		if p.Name == "usb" {
			return p.ID
		}
	}
	return ""
}

func stopRig(t *testing.T) (*rig, OwnBackup, keyState) {
	t.Helper()
	r := rigged(t)
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	r.disk("usb")
	r.number("before")
	first := r.made()
	r.pumped()
	r.number("after")
	r.c.t = r.c.t.Add(24 * time.Hour)
	return r, first, r.keyNow()
}

func (c stopCase) goesOn(t *testing.T, r *rig, first OwnBackup, old keyState) {
	t.Helper()
	r.restart()
	r.pumped()
	r.pumped()
	c.after(t, r, first, old)
	for _, dir := range []string{dirStage, dirTrial} {
		if left, _ := os.ReadDir(filepath.Join(r.data, dirBackups, dir)); len(left) > 0 {
			t.Errorf("%s is left", dir)
		}
	}
	it := r.made()
	r.pumped()
	if r.state(it.ID, places.Here) != spotDone {
		t.Errorf("%+v", it)
	}
	if res, err := r.back(t.Context(), it.ID); err != nil {
		t.Errorf("%+v %v", res, err)
	}
	if first := r.items()[first.ID]; first.Status == itemDone {
		if res, err := r.back(t.Context(), first.ID); err != nil {
			t.Errorf("the backup from before: %+v %v", res, err)
		}
	}
	r.pumped()
	snaps, err := r.fake.List(t.Context(), r.area(places.Here))
	if err != nil {
		t.Error(err)
	}
	for _, x := range snaps {
		id, _ := backupOf(x)
		if got := r.items()[id]; got.Status != itemDone {
			t.Errorf("%s lies there and is %q", id, got.Status)
		}
	}
}

func TestAServerThatStopsAnywhereGoesOn(t *testing.T) {
	t.Parallel()
	for _, c := range stopCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var seen []string
			for n := 1; ; n++ {
				r, first, key := stopRig(t)
				at := r.cutAt(n, func(old *rig) { c.do(t, old, first) })
				if at != "" {
					seen = append(seen, at)
				}
				ok := t.Run(fmt.Sprint(n, " ", at), func(t *testing.T) {
					r.t = t
					c.goesOn(t, r, first, key)
				})
				if at == "" || !ok {
					break
				}
			}
			if len(seen) < c.steps {
				t.Errorf("only %d stops: %q", len(seen), seen)
			}
		})
	}
}

func TestAnEngineThatStopsAtAnyCallGoesOn(t *testing.T) {
	t.Parallel()
	for _, c := range stopCases {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, late %v", c.name, late), func(t *testing.T) {
				t.Parallel()
				for n := 1; ; n++ {
					r, first, old := stopRig(t)
					before := len(r.fake.Calls())
					if late {
						r.fake.StopAfter(n)
					} else {
						r.fake.StopBefore(n)
					}
					c.do(t, r, first)
					calls := r.fake.Calls()[before:]
					at := ""
					if len(calls) >= n {
						at = string(calls[n-1].Op)
					}
					ok := t.Run(fmt.Sprint(n, " ", at), func(t *testing.T) {
						r.t = t
						c.goesOn(t, r, first, old)
					})
					if at == "" || !ok {
						return
					}
				}
			})
		}
	}
}

func TestAStagingThatIsNoneIsPutAside(t *testing.T) {
	t.Parallel()
	r, first, _ := stopRig(t)
	if _, err := r.back(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(r.svc.staging(), nameDB), "torn")
	r.restart()
	st, err := r.Status(t.Context())
	if err != nil || r.numbered() != "after" || st.LastRestore == nil || st.LastRestore.Error != TroubleDamaged || st.LastRestore.NeedsRestart || !there(filepath.Join(r.data, dirAside)) {
		t.Fatalf("%+v %v", st.LastRestore, err)
	}
	r.c.t = time.Now().Add(previousKeep + time.Hour)
	r.tick(t.Context())
	if there(filepath.Join(r.data, dirAside)) {
		t.Fatal("it stays with the key of Stash in it")
	}
}

func TestTheSameBackupRestoresTwiceAndNewerOnesStay(t *testing.T) {
	t.Parallel()
	r, first, _ := stopRig(t)
	if _, err := r.Pin(t.Context(), first.ID, true); err != nil {
		t.Fatal(err)
	}
	newer := r.made()
	r.pumped()
	plan := BackupPlanChange{Preset: presetFull, Schedule: "0 4 * * *", Places: []string{places.Here, r.other()}}
	if _, err := r.SetPlan(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		res, err := r.back(t.Context(), first.ID)
		if err != nil || res.Copy == "" {
			t.Fatalf("round %d: %+v %v", round, res, err)
		}
		r.c.t = r.c.t.Add(time.Minute)
		r.restart()
		r.pumped()
		got := r.items()
		if r.numbered() != "before" || !got[first.ID].Pinned || got[newer.ID].Status != itemDone || got[res.Copy].Trigger != triggerRestore || len(got) != 3+round {
			t.Fatalf("round %d: %+v", round, got)
		}
		if now, err := r.Plan(t.Context()); err != nil || now.Preset != plan.Preset || now.Schedule != plan.Schedule || !slices.Equal(now.Places, plan.Places) {
			t.Fatalf("round %d: %+v %v", round, now, err)
		}
		if there(filepath.Join(r.data, keptRows)) {
			t.Fatal("the list would be put back at the next start as well")
		}
		r.number("after")
	}
	if _, err := r.back(t.Context(), newer.ID); err != nil {
		t.Fatal(err)
	}
	dropped := 0
	r.o.Dropped = func() { dropped++ }
	for range 2 {
		if err := r.CancelRestore(t.Context()); err != nil || dropped != 1 {
			t.Fatal(dropped, err)
		}
	}
	r.restart()
	if st, _ := r.Status(t.Context()); r.numbered() != "after" || st.LastRestore != nil {
		t.Fatalf("a cancelled restore took place: %+v", st.LastRestore)
	}
}

func TestARestoreThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	r, first, _ := stopRig(t)
	if _, err := r.st.DB.ExecContext(t.Context(), "UPDATE goose_db_version SET version_id = 1 WHERE version_id > 0"); err != nil {
		t.Fatal(err)
	}
	older := r.made()
	res, err := r.back(t.Context(), older.ID)
	if err == nil || res.Error != TroubleOlder || there(r.svc.staging()) || there(filepath.Join(r.data, dirPart)) {
		t.Fatalf("%+v %v", res, err)
	}
	for _, it := range r.items() {
		if it.Trigger == triggerRestore && it.Status != itemDeleting {
			t.Fatalf("the copy made before it is left: %+v", it)
		}
	}
	if _, err := r.back(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Forget(); err != nil || there(filepath.Join(r.data, ownLastFile)) {
		t.Fatal(err)
	}
}

func TestNothingWaitsForTheStartBeforeItIsOnTheDisk(t *testing.T) {
	t.Parallel()
	r, first, _ := stopRig(t)
	synced := map[string]bool{}
	pending := filepath.Join(r.svc.staging(), pendingFile)
	r.svc.sync = func(name string) error {
		if there(pending) && !synced[filepath.Join(r.data, dirPart, nameDB)] {
			t.Errorf("the restore waits before its files are on the disk: %v", synced)
		}
		synced[name] = true
		return syncPath(name)
	}
	if _, err := r.back(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(r.data, dirPart, nameDB), filepath.Join(r.data, dirPart), pending + ".new", r.svc.staging(), r.data} {
		if !synced[name] {
			t.Errorf("%s is not on the disk", name)
		}
	}
	if err := r.CancelRestore(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.svc.sync = func(string) error { return os.ErrPermission }
	if _, err := r.back(t.Context(), first.ID); err == nil || there(pending) {
		t.Fatal("a restore that is not on the disk waits for the start")
	}
}
