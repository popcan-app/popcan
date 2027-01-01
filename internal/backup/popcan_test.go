package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
)

func (r *rig) area(place string) engine.Area {
	r.t.Helper()
	row, ok, err := r.areaOf(r.t.Context(), ThingPopcan, place)
	if err != nil || !ok {
		r.t.Fatalf("no area in %s: %v", place, err)
	}
	keys, err := r.keys.read()
	if err != nil {
		r.t.Fatal(err)
	}
	a, err := r.door(r.t.Context(), &row, keys.Key, "")
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *rig) keyNow() keyState {
	r.t.Helper()
	k, err := r.keys.read()
	if err != nil {
		r.t.Fatal(err)
	}
	return k
}

func TestTheKeyIsWholeOrRefused(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 200 {
		k, err := newKey(rand.Reader)
		if err != nil || seen[k] || len(k) != len("PCBK2-XXXXX-XXXXX-XXXXX-XXXXX-XXXXX-XXXXX-XXXXX") {
			t.Fatal(k, err)
		}
		seen[k] = true
		for _, typed := range []string{k, strings.ToLower(k), " " + strings.ReplaceAll(k, "-", " ") + "\n", strings.ReplaceAll(k, "-", "")} {
			if got, err := parseKey(typed); err != nil || got != k {
				t.Fatalf("%q: %q %v", typed, got, err)
			}
		}
		at := len(keyPrefix) + 1 + int(k[8])%5
		other := byte('A')
		if k[at] == other {
			other = 'B'
		}
		for _, typed := range []string{k[:len(k)-1], k + "A", k[:at] + string(other) + k[at+1:], "PCBK1" + k[5:], ""} {
			if _, err := parseKey(typed); !errors.Is(err, ErrKey) {
				t.Fatalf("%q was taken: %v", typed, err)
			}
		}
	}
}

func TestASlipInTheKeyIsAlwaysNoticed(t *testing.T) {
	t.Parallel()
	text, err := newKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	letters := []byte(strings.ReplaceAll(strings.TrimPrefix(text, keyPrefix), "-", ""))
	refused := func(typed []byte) {
		t.Helper()
		if _, err := parseKey(keyPrefix + string(typed)); !errors.Is(err, ErrKey) {
			t.Fatalf("%s was taken for %s", typed, letters)
		}
	}
	for i := range letters {
		for _, l := range []byte(keyLetters) {
			if typed := slices.Clone(letters); typed[i] != l {
				typed[i] = l
				refused(typed)
			}
		}
		for j := range i {
			if typed := slices.Clone(letters); typed[i] != typed[j] {
				typed[i], typed[j] = typed[j], typed[i]
				refused(typed)
			}
		}
	}
	key := make([]byte, len(letters))
	for i, l := range letters {
		key[i] = byte(strings.IndexByte(keyLetters, l))
	}
	for i := range key {
		for j := range i {
			for a := byte(1); a < 32; a++ {
				for b := byte(1); b < 32; b++ {
					key[i] ^= a
					key[j] ^= b
					if keyCheck(key) == keyWhole {
						t.Fatalf("letters %d and %d may be wrong together", j, i)
					}
					key[i] ^= a
					key[j] ^= b
				}
			}
		}
	}
	if keyCheck(key) != keyWhole {
		t.Fatal("the key itself is refused")
	}
	guess := mrand.New(mrand.NewPCG(1, 2))
	for range 200_000 {
		for i := range key {
			key[i] = byte(guess.IntN(32))
		}
		if keyCheck(key) == keyWhole {
			t.Fatal("letters by chance are a key")
		}
	}
}

func FuzzParseKey(f *testing.F) {
	k, _ := newKey(rand.Reader)
	f.Add(k)
	f.Add("PCBK2-AAAAA")
	f.Fuzz(func(t *testing.T, s string) {
		k, err := parseKey(s)
		if err != nil {
			return
		}
		if again, err := parseKey(k); err != nil || again != k {
			t.Fatalf("%q became %q and %q", s, k, again)
		}
	})
}

func TestTheRulesOfKeeping(t *testing.T) {
	t.Parallel()
	day := func(n int) time.Time { return time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC).AddDate(0, 0, -n) }
	var daily []time.Time
	for n := range 200 {
		daily = append(daily, day(n))
	}
	for name, c := range map[string]struct {
		all  []time.Time
		keep BackupKeep
		want []int
	}{
		"a week of days":           {daily[:10], RulesLight.Keep, []int{0, 1, 2, 3, 4, 5, 6}},
		"days are counted by days": {[]time.Time{day(0), day(0).Add(-time.Hour), day(3), day(9)}, BackupKeep{Daily: 2}, []int{0, 2}},
		"the newest stays":         {daily[:3], BackupKeep{}, []int{0}},
		"the last ones":            {daily[:5], BackupKeep{Last: 3}, []int{0, 1, 2}},
		"weeks end on Sunday":      {daily[:20], BackupKeep{Weekly: 3}, []int{0, 5, 12}},
		"months":                   {daily, BackupKeep{Monthly: 3}, []int{0, 25, 55}},
		"nothing":                  {nil, RulesFull.Keep, nil},
	} {
		var got []int
		for i, stays := range keepers(c.all, c.keep) {
			if stays {
				got = append(got, i)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestABackupGoesHereAndIsCopied(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it := r.made()
	if r.state(it.ID, places.Here) != spotDone || r.state(it.ID, disk) != spotWaiting || it.Size == 0 || it.Added == 0 {
		t.Fatalf("%+v", it)
	}
	r.pumped()
	if r.state(it.ID, disk) != spotDone {
		t.Fatalf("%+v", r.items())
	}
	st, err := r.Status(t.Context())
	if err != nil || st.Count != 1 || st.Places != 2 || st.PlacesGood != 2 || st.Last == nil || st.Last.ID != it.ID || st.LastGood != it.Created || st.Work != nil || st.Blocked != "" || st.Next == 0 {
		t.Fatalf("%+v %v", st, err)
	}
	if there(filepath.Join(r.data, dirBackups, dirStage, it.ID)) {
		t.Fatal("the stage is left with the key of Stash in it")
	}
	if n := r.told.take(); len(n) != 0 {
		t.Fatalf("%+v", n)
	}
}

func TestANewPlaceGetsTheNewestBackup(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	first, newest := r.made(), r.made()
	disk := r.disk("usb")
	r.pumped()
	if r.state(first.ID, disk) != "" || r.state(newest.ID, disk) != spotDone {
		t.Fatalf("%+v", r.items())
	}
	plan, err := r.Plan(t.Context())
	if err != nil || !slices.Equal(plan.Places, []string{places.Here, disk}) {
		t.Fatalf("%+v %v", plan, err)
	}
	if err := r.RemovePlace(t.Context(), disk); err != nil {
		t.Fatal(err)
	}
	if plan, _ = r.Plan(t.Context()); !slices.Equal(plan.Places, []string{places.Here}) || r.state(newest.ID, disk) != "" || !there(filepath.Join(r.disks.Root, "usb")) {
		t.Fatalf("%+v", plan)
	}
}

func TestWithoutThisServerABackupGoesStraightToThePlaces(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	one, two := r.disk("one"), r.disk("two")
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetLight, Schedule: defaultCron, Places: []string{two, one}}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(r.disks.Root, "two")); err != nil {
		t.Fatal(err)
	}
	it := r.made()
	if r.state(it.ID, one) != spotDone || r.state(it.ID, places.Here) != "" || r.state(it.ID, two) == spotDone {
		t.Fatalf("%+v", it)
	}
	if n := r.told.take(); len(n) != 0 {
		t.Fatalf("the disks tell that one is away: %+v", n)
	}
	if all, err := r.Places(t.Context()); err != nil || all.Items[2].Error != TroubleAway {
		t.Fatalf("%+v %v", all.Items, err)
	}
	r.made()
	if n := r.told.take(); len(n) != 0 {
		t.Fatalf("told again: %+v", n)
	}
}

func TestPlansAreHeldToTheirWords(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	own := BackupRules{Keep: BackupKeep{Last: 2}, CheckEvery: everyWeek, CheckParts: 3}
	here := []string{places.Here}
	for name, in := range map[string]BackupPlanChange{
		"no schedule":          {Preset: presetLight, Schedule: "often", Places: here},
		"an unknown place":     {Preset: presetLight, Schedule: defaultCron, Places: []string{"x"}},
		"the same place twice": {Preset: presetLight, Schedule: defaultCron, Places: []string{places.Here, places.Here}},
		"own without rules":    {Preset: presetOwn, Schedule: defaultCron, Places: here},
		"rules for a preset":   {Preset: presetFull, Schedule: defaultCron, Places: here, Rules: &own},
		"a check of no parts":  {Preset: presetOwn, Schedule: defaultCron, Places: here, Rules: &BackupRules{CheckEvery: everyWeek}},
	} {
		if _, err := r.SetPlan(t.Context(), in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetOwn, Schedule: "0 3 * * *", Places: here, Rules: &own})
	if err != nil || got.Rules != own || got.Schedule != "0 3 * * *" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestThePlanRunsAndThins(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetOwn, Schedule: defaultCron, Places: []string{places.Here, disk}, Rules: &BackupRules{Keep: BackupKeep{Daily: 2}}}); err != nil {
		t.Fatal(err)
	}
	kept := r.made()
	r.c.t = r.began
	if _, err := r.Pin(t.Context(), kept.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{
		time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC), time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC), time.Date(2026, 12, 5, 18, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 6, 18, 1, 0, 0, time.UTC), time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
	} {
		r.c.t = at
		r.tick(t.Context())
	}
	var planned []int64
	for _, it := range r.items() {
		if it.Trigger == triggerSchedule {
			planned = append(planned, it.Created)
			if len(it.Places) != 2 || it.Places[0].State != spotDone || it.Places[1].State != spotDone {
				t.Errorf("%+v", it)
			}
		}
	}
	slices.Sort(planned)
	if want := []int64{time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC).Unix(), time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Unix()}; !slices.Equal(planned, want) || r.state(kept.ID, disk) != spotDone {
		t.Fatalf("%v, want %v", planned, want)
	}
	for _, place := range []string{places.Here, disk} {
		if snaps, err := r.fake.List(t.Context(), r.area(place)); err != nil || len(snaps) != 3 {
			t.Fatalf("%s holds %d: %v", place, len(snaps), err)
		}
	}
	if _, err := r.Delete(t.Context(), kept.ID); !errors.Is(err, ErrPinned) {
		t.Fatal(err)
	}
}

func TestADeletedBackupLeavesEachPlaceWhenThatAnswers(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it, other := r.made(), r.made()
	r.pumped()
	marker, away := filepath.Join(r.disks.Root, "usb"), filepath.Join(r.disks.Root, "away")
	if err := os.Rename(marker, away); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Delete(t.Context(), it.ID); err != nil || got.Status != itemDeleting {
		t.Fatalf("%+v %v", got, err)
	}
	r.pumped()
	if r.state(it.ID, places.Here) != "" || r.state(it.ID, disk) != spotDone {
		t.Fatalf("%+v", r.items()[it.ID])
	}
	if err := os.Rename(away, marker); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if got := r.items(); len(got) != 1 || got[other.ID].ID == "" {
		t.Fatalf("%+v", got)
	}
}

func TestAPlaceThatKeepsEverythingIsLeftAlone(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it := r.made()
	r.made()
	r.pumped()
	r.fake.Fail(r.area(disk).Name, enginetest.Forget, engine.ErrRefused)
	if _, err := r.Delete(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if got := r.items()[it.ID]; got.Status != itemDone || len(got.Places) != 1 || got.Places[0].State != spotKept {
		t.Fatalf("%+v", got)
	}
	if x, err := r.placeNow(t.Context(), disk); err != nil || !x.KeepsAll || x.Error != "" {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestAFailedBackupSaysWhyAndLeavesNothing(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	var failed, finished []string
	r.o.Failed = func(_ context.Context, id, code string) { failed = append(failed, code) }
	r.o.Finished = func(_ context.Context, id string) { finished = append(finished, id) }
	r.lim = Limits{Entries: 10, Bytes: 10}
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	it, err := r.CreateNow(t.Context())
	if err != nil || it.Status != itemFailed || it.Error != TroubleTooLarge || !slices.Equal(failed, []string{"too-large"}) || it.Contents == nil {
		t.Fatalf("%+v %v %v", it, err, failed)
	}
	if left, _ := os.ReadDir(filepath.Join(r.data, dirBackups, dirStage)); len(left) != 0 {
		t.Fatalf("%v", left)
	}
	if _, err := r.Restore(t.Context(), it.ID, ""); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	if _, err := r.Pin(t.Context(), it.ID, true); !errors.Is(err, ErrNotDone) {
		t.Fatal(err)
	}
	r.lim = DefaultLimits
	r.made()
	if len(finished) != 1 {
		t.Fatal(finished)
	}
}

func TestTwoMissedPlansAreToldAndOneIsNot(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.fake.Fail("", enginetest.Any, engine.ErrFailed)
	for day, want := range []int{0, 1, 1} {
		r.c.t = time.Date(2026, 12, 5+day, 18, 0, 0, 0, time.UTC)
		if err := r.planned(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := r.told.take(); len(n) != want || want == 1 && (n[0].Backup == "" || n[0].Why != TroubleFailed) {
			t.Fatalf("day %d: %+v", day, n)
		}
	}
	r.fake.Fail("", enginetest.Any, engine.ErrCannotRun)
	r.c.t = r.c.t.AddDate(0, 0, 1)
	_ = r.planned(t.Context())
	if st, _ := r.Status(t.Context()); st.Blocked != TroubleEngine {
		t.Fatalf("%+v", st)
	}
	r.fake.Fail("", enginetest.Any, nil)
	r.made()
	if st, _ := r.Status(t.Context()); st.Blocked != "" {
		t.Fatalf("%+v", st)
	}
}

func TestAFullDiskHasItsOwnWord(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	free := int64(10)
	r.svc.SetFree(func() (int64, error) { return free, nil })
	it, err := r.CreateNow(t.Context())
	if err != nil || it.Error != TroubleNoSpace {
		t.Fatalf("%+v %v", it, err)
	}
	if n := r.told.take(); len(n) != 1 || n[0].Why != TroubleNoSpace {
		t.Fatalf("%+v", n)
	}
	st, _ := r.Status(t.Context())
	if st.Free != 10 || st.Needed <= 10 {
		t.Fatalf("%+v", st)
	}
	free = 1 << 40
	full := r.made()
	if st, _ = r.Status(t.Context()); st.Needed == 0 {
		t.Fatal("nothing needed")
	}
	free = st.Needed + full.Size - 1
	res, err := r.back(t.Context(), full.ID)
	if err != nil || res.Copy != "" || res.CopySkipped != TroubleNoSpace || !res.NeedsRestart {
		t.Fatalf("the copy takes the room of the restore: %+v %v", res, err)
	}
	free = full.Size
	if res, err := r.back(t.Context(), full.ID); err == nil || res.Error != TroubleNoSpace {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestDamageHereIsHealedFromTheFiles(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	put(t, filepath.Join(r.data, dirSkills, "shop", "big.txt"), strings.Repeat("the same in every backup", 400000))
	it := r.made()
	r.fake.Rot(r.area(places.Here))
	if err := r.Check(t.Context(), places.Here, true); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	if n := r.told.take(); len(n) != 2 || n[0].Why != TroubleDamaged || n[0].Place != places.Here || !n[1].Whole || n[1].Place != places.Here {
		t.Fatalf("%+v", n)
	}
	x, err := r.placeNow(t.Context(), places.Here)
	if err != nil || x.Error != "" || x.Count != 2 || x.Lost != 0 || x.Whole == 0 {
		t.Fatalf("%+v %v", x, err)
	}
	if _, err := r.back(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDamageElsewhereIsHealedByACopy(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it := r.made()
	r.pumped()
	r.fake.Damage(r.area(disk))
	if err := r.Check(t.Context(), disk, false); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	r.pumped()
	if x, err := r.placeNow(t.Context(), disk); err != nil || x.Error != "" || x.Lost != 0 || r.state(it.ID, disk) != spotDone {
		t.Fatalf("%+v %v", x, err)
	}
	if _, err := r.Restore(t.Context(), it.ID, disk); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	if st, _ := r.Status(t.Context()); st.LastRestore == nil || st.LastRestore.Error != "" {
		t.Fatalf("%+v", st.LastRestore)
	}
}

func TestWhatCannotBeHealedIsMarkedAndToldOnce(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	put(t, filepath.Join(r.data, dirSkills, "shop", "big.txt"), strings.Repeat("only in the first backup", 400000))
	it := r.made()
	if err := os.RemoveAll(filepath.Join(r.data, dirSkills)); err != nil {
		t.Fatal(err)
	}
	r.fake.Damage(r.area(places.Here))
	for range 2 {
		if err := r.Check(t.Context(), places.Here, true); err != nil {
			t.Fatal(err)
		}
		r.svc.Wait()
	}
	if n := r.told.take(); len(n) != 1 {
		t.Fatalf("%+v", n)
	}
	if r.state(it.ID, places.Here) != spotDamaged {
		t.Fatalf("%+v", r.items()[it.ID])
	}
	if _, err := r.Restore(t.Context(), it.ID, ""); !errors.Is(err, engine.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestServiceTimeReadsPartsAndTriesARestore(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	it := r.made()
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetFull, Schedule: defaultCron, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	for week := range 8 {
		if n, err := r.Upkeep(t.Context()); err != nil || n != 1 {
			t.Fatalf("week %d: %d %v", week, n, err)
		}
		if n, err := r.Upkeep(t.Context()); err != nil || n != 0 {
			t.Fatalf("week %d, the same night: %d %v", week, n, err)
		}
		x, _ := r.placeNow(t.Context(), places.Here)
		if x.Part != week+1 || x.Parts != 8 || (x.Whole != 0) != (week == 7) || x.Trial == nil || x.Trial.Error != "" || x.Trial.Backup != it.ID {
			t.Fatalf("week %d: %+v %+v", week, x, x.Trial)
		}
		r.c.t = r.c.t.AddDate(0, 0, 7)
	}
	if there(filepath.Join(r.data, dirBackups, dirTrial)) {
		t.Fatal("the trial is left with the key of Stash in it")
	}
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetOff, Schedule: defaultCron, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	r.c.t = r.c.t.AddDate(1, 0, 0)
	if n, err := r.Upkeep(t.Context()); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if st, _ := r.Status(t.Context()); st.Next != 0 {
		t.Fatal(st.Next)
	}
}

func TestATrialFindsAKeyThatOpensNothing(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	put(t, filepath.Join(r.data, nameKey), "k")
	r.made()
	r.o.Opens = func(context.Context, *sql.DB, string) error { return errors.New("no") }
	if err := r.Trial(t.Context(), places.Here); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	if x, _ := r.placeNow(t.Context(), places.Here); x.Trial == nil || x.Trial.Error != TroubleDamaged {
		t.Fatalf("%+v", x.Trial)
	}
}

func TestTheKeyChangesInEveryPlace(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it := r.made()
	r.pumped()
	before := r.keyNow()
	if a, err := r.CheckKey(t.Context(), strings.ToLower(before.Key)); err != nil || a.Result != "current" {
		t.Fatal(a, err)
	}
	marker, away := filepath.Join(r.disks.Root, "usb"), filepath.Join(r.disks.Root, "away")
	if err := os.Rename(marker, away); err != nil {
		t.Fatal(err)
	}
	facts, err := r.ChangeKey(t.Context())
	if err != nil || facts.ID == before.id() || facts.Saved || facts.Change == nil || len(facts.Change.Places) != 2 {
		t.Fatalf("%+v %v", facts, err)
	}
	r.pumped()
	facts, _ = r.Key(t.Context())
	if !facts.Change.Places[0].Done || facts.Change.Places[1].Done || facts.Change.Places[1].Error != TroubleAway {
		t.Fatalf("%+v", facts.Change)
	}
	if a, _ := r.CheckKey(t.Context(), before.Key); a.Result != "old" {
		t.Fatal(a)
	}
	if _, err := r.ChangeKey(t.Context()); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if text, err := r.ShowKey(t.Context()); err != nil || !slices.Equal(text.Old, []string{before.Key}) {
		t.Fatal(text, err)
	}
	if err := os.Rename(away, marker); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if facts, _ = r.Key(t.Context()); facts.Change != nil {
		t.Fatalf("%+v", facts.Change)
	}
	if text, _ := r.ShowKey(t.Context()); len(text.Old) != 0 {
		t.Fatal("the old key stays")
	}
	for _, place := range []string{places.Here, disk} {
		a := r.area(place)
		if keys, err := r.fake.Keys(t.Context(), a); err != nil || slices.ContainsFunc(keys, func(k engine.Key) bool { return !k.Current && !strings.HasPrefix(k.Name, writerKeys) }) {
			t.Fatalf("%+v %v", keys, err)
		}
		a.Key = before.secret()
		if _, err := r.fake.Keys(t.Context(), a); !errors.Is(err, engine.ErrKey) {
			t.Fatalf("%s opens with the old key: %v", place, err)
		}
	}
	if _, err := r.back(t.Context(), it.ID); err != nil {
		t.Fatal(err)
	}
}

func TestStartingOverLeavesNothingOfTheOldKey(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	old := r.made()
	if _, err := r.Pin(t.Context(), old.ID, true); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	before := r.keyNow()
	areas := []engine.Area{r.area(places.Here), r.area(disk)}
	r.c.t = r.c.t.Add(time.Minute)
	if _, err := r.StartOver(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	r.pumped()
	got := r.items()
	if len(got) != 1 || got[old.ID].ID != "" {
		t.Fatalf("%+v", got)
	}
	for id := range got {
		if r.state(id, places.Here) != spotDone || r.state(id, disk) != spotDone {
			t.Fatalf("%+v", got[id])
		}
	}
	for _, a := range areas {
		if there(a.Reach.Folder) {
			t.Fatal("an area of the old key is left:", a.Name)
		}
	}
	if k := r.keyNow(); k.Key == before.Key || len(k.Old) != 0 || k.Over {
		t.Fatalf("%+v", k.id())
	}
}

func TestALostKeyStopsBackupsUntilItIsPutBack(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(string) error{
		"gone":   os.Remove,
		"broken": func(at string) error { return os.WriteFile(at, []byte("{"), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rigged(t)
			it := r.made()
			key := r.keyNow().Key
			if err := lose(filepath.Join(KeysDir(r.data), fileKey)); err != nil {
				t.Fatal(err)
			}
			r.restart()
			if n := r.told.take(); len(n) != 1 || n[0].Why != TroubleKey || n[0].Place != "" {
				t.Fatalf("%+v", n)
			}
			if st, _ := r.Status(t.Context()); st.Blocked != TroubleKey {
				t.Fatalf("%+v", st)
			}
			if _, err := r.Create(t.Context()); !errors.Is(err, ErrKeyFile) {
				t.Fatal(err)
			}
			other, _ := newKey(rand.Reader)
			back := r.told.keyBack()
			if _, err := r.PutKey(t.Context(), other); !errors.Is(err, ErrKey) || r.told.keyBack() != back {
				t.Fatal(err)
			}
			if f, err := r.PutKey(t.Context(), strings.ToLower(key)); err != nil || !f.Saved || f.Broken || r.told.keyBack() != back+1 {
				t.Fatalf("%+v %v", f, err)
			}
			if _, err := r.back(t.Context(), it.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTheListIsReadFromTheAreas(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	it := r.made()
	r.pumped()
	if err := errors.Join(r.q.BackupItemsClear(t.Context()), r.q.BackupAreasClear(t.Context())); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.pumped()
	got := r.items()[it.ID]
	if got.Status != itemDone || got.Created != it.Created || got.Size != it.Size || !slices.Equal(got.Parts, it.Parts) || r.state(it.ID, places.Here) != spotDone {
		t.Fatalf("%+v, want %+v", got, it)
	}
	r.made()
	r.pumped()
	if r.state(it.ID, disk) != spotDone {
		t.Fatalf("%+v", r.items())
	}
	snaps, _ := r.fake.List(t.Context(), r.area(places.Here))
	if err := r.fake.Forget(t.Context(), r.area(places.Here), []string{snaps[0].ID}); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.pumped()
	if r.state(it.ID, places.Here) != "" || r.state(it.ID, disk) != spotDone {
		t.Fatalf("%+v", r.items()[it.ID])
	}
}

func TestAnAreaThatIsGoneIsNotQuietlyMadeAgain(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.made()
	r.fake.Fail("", enginetest.Any, engine.ErrNoArea)
	it, err := r.CreateNow(t.Context())
	if err != nil || it.Error != TroubleGone {
		t.Fatalf("%+v %v", it, err)
	}
	if n := r.told.take(); len(n) != 1 || n[0].Why != TroubleGone {
		t.Fatalf("%+v", n)
	}
	if slices.ContainsFunc(r.fake.Calls()[len(r.fake.Calls())-3:], func(c enginetest.Call) bool { return c.Op == enginetest.Init }) {
		t.Fatal("a new area hides the loss")
	}
	r.fake.Fail("", enginetest.Any, nil)
	if x, err := r.TestPlace(t.Context(), places.Here); err != nil || x.Place == nil || x.Place.Error != "" {
		t.Fatalf("%+v %v", x, err)
	}
	r.made()
}

func TestAMoveOfPopcanLosesNoBackupsAndSaysNone(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	first := r.made()
	r.pumped()
	areas := AreasDir(r.data)
	// goes puts the disk of one server away and that of another one in its place.
	goes := func(from, to string) {
		t.Helper()
		for _, x := range [][2]string{{areas, from}, {to, areas}} {
			if !there(x[0]) {
				continue
			}
			r.fake.Moved(filepath.Join(x[0], ThingPopcan), filepath.Join(x[1], ThingPopcan))
			if err := os.Rename(x[0], x[1]); err != nil {
				t.Fatal(err)
			}
		}
		put(t, r.o.Came, "")
		r.restart()
		r.pumped()
		if n := r.told.take(); len(n) != 0 {
			t.Fatalf("the owner hears %+v", n)
		}
		if there(r.o.Came) {
			t.Fatal("the backups here begin anew at every start")
		}
	}
	home, attic := t.TempDir()+"/home", t.TempDir()+"/attic"
	goes(home, attic)
	if r.state(first.ID, disk) != spotDone {
		t.Fatalf("the backup elsewhere is gone: %+v", r.items())
	}
	second := r.made()
	r.pumped()
	if r.state(second.ID, places.Here) != spotDone {
		t.Fatalf("no backup on the new server: %+v", r.items())
	}
	goes(attic, home)
	for id, where := range map[string]string{first.ID: places.Here, second.ID: disk} {
		if r.state(id, where) != spotDone {
			t.Errorf("after the way back %s is %q", where, r.state(id, where))
		}
	}
	r.made()
	r.fake.Moved(filepath.Join(areas, ThingPopcan), t.TempDir())
	if err := os.RemoveAll(areas); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.pumped()
	if n := r.told.take(); len(n) == 0 || n[0].Why != TroubleGone {
		t.Fatalf("a real loss is not told: %+v", n)
	}
}

func TestNothingBeginsBeforeTheRunsOfTheLastServerAreGone(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	left := filepath.Join(r.data, dirBackups, dirStage, "bk_x", nameKey)
	put(t, left, "key")
	put(t, filepath.Join(r.data, dirPart, nameKey), "key")
	fails := true
	r.o.Sweep = func(context.Context) error {
		if fails {
			return errors.New("the engine is away")
		}
		return nil
	}
	if _, err := r.Create(t.Context()); !errors.Is(err, engine.ErrCannotRun) || !there(left) || len(r.fake.Calls()) != 0 {
		t.Fatalf("%v %v", err, r.fake.Calls())
	}
	fails = false
	r.tick(t.Context())
	if there(left) || there(filepath.Join(r.data, dirPart)) {
		t.Fatal("left behind")
	}
	r.made()
	if calls := r.fake.Calls(); calls[0].Op != enginetest.Init || !slices.ContainsFunc(calls, func(c enginetest.Call) bool { return c.Op == enginetest.Unlock }) {
		t.Fatalf("%v", calls)
	}
}

func TestAPlaceIsAddedAgainAfterACopyWasCut(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.pumped()
	pl, err := r.book.Get(disk)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := r.keys.read()
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.book.Area(t.Context(), pl, ThingPopcan, keys.secret(), "")
	if err != nil {
		t.Fatal(err)
	}
	cut := func() {
		t.Helper()
		if err := r.RemovePlace(t.Context(), disk); err != nil {
			t.Fatal(err)
		}
		r.fake.StopBefore(1)
		if err := r.fake.Prune(t.Context(), a); !errors.Is(err, engine.ErrInterrupted) {
			t.Fatal(err)
		}
		r.fake.Start()
	}
	cut()
	disk = r.disk("usb")

	if _, err := r.fake.AddKey(t.Context(), a, engine.NewSecret("another"), "popcan-writer-7-aaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	cut()
	x, err := r.SavePlace(t.Context(), "", onDisk("usb"))
	if err != nil || x.Place != nil || x.Error != TroubleLocked {
		t.Fatalf("%+v %v", x, err)
	}
	if err := r.fake.Prune(t.Context(), a); !errors.Is(err, engine.ErrLocked) {
		t.Fatal("the lock of another server was taken away:", err)
	}
}

func TestAPlaceThatFailsItsTestIsNotKept(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.plug("usb")
	r.fake.Fail("", enginetest.AddKey, engine.ErrRefused)
	x, err := r.SavePlace(t.Context(), "", onDisk("usb"))
	if err != nil || x.Place != nil || x.Step != string(places.StepWrite) || x.Error != TroubleRefused {
		t.Fatalf("%+v %v", x, err)
	}
	if l, _ := r.Places(t.Context()); len(l.Items) != 1 {
		t.Fatalf("%+v", l)
	}
	var wrong *places.Wrong
	if _, err := r.SavePlace(t.Context(), "", BackupPlaceInput{Kind: "disk", Name: "USB", Folder: "usb", Disk: "../x"}); !errors.As(err, &wrong) || wrong.Field != "disk" {
		t.Fatal(err)
	}
	if _, err := r.SavePlace(t.Context(), places.Here, onDisk("usb")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestOneWorkAtATime(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	it := r.made()
	release := r.fake.Hold(r.area(places.Here).Name)
	defer release()
	r.c.t = r.c.t.Add(time.Minute)
	if _, err := r.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := r.Status(t.Context())
	if err != nil || st.Work == nil || st.Work.Kind != "backup" || st.Last == nil || st.Last.Status != itemRunning || !r.svc.Running() {
		t.Fatalf("%+v %v", st, err)
	}
	if again, err := r.Create(t.Context()); err != nil || again.ID != st.Last.ID {
		t.Fatalf("a second wish makes a second backup: %+v %v", again, err)
	}
	for name, err := range map[string]error{
		"restore": func() error { _, err := r.Restore(t.Context(), it.ID, ""); return err }(),
		"cancel":  r.CancelRestore(t.Context()),
		"check":   r.Check(t.Context(), places.Here, false),
		"trial":   r.Trial(t.Context(), places.Here),
		"change":  func() error { _, err := r.ChangeKey(t.Context()); return err }(),
		"over":    func() error { _, err := r.StartOver(t.Context(), false); return err }(),
		"test":    func() error { _, err := r.TestPlace(t.Context(), places.Here); return err }(),
		"delete":  func() error { _, err := r.Delete(t.Context(), st.Last.ID); return err }(),
	} {
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v", name, err)
		}
	}
	release()
	r.svc.Wait()
}

func TestAClosingServerCutsABackupOff(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.o.Failed = func(context.Context, string, string) { t.Error("the owner is told of a restart") }
	r.made()
	defer r.fake.Hold(r.area(places.Here).Name)()
	it, err := r.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Get(t.Context(), it.ID); err != nil || got.Status != itemFailed || got.Error != TroubleInterrupted || r.svc.Running() {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestNoBackupHoldsTheKey(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.disk("usb")
	it := r.made()
	key := r.keyNow().Key
	dir := t.TempDir()
	snaps, err := r.fake.List(t.Context(), r.area(places.Here))
	if err != nil || len(snaps) != 1 {
		t.Fatal(err)
	}
	if err := r.fake.Restore(t.Context(), r.area(places.Here), snaps[0].ID, "", engine.Target{Folder: dir}, nil); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(dir, func(at string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.Contains(text(at), key) {
			t.Errorf("the key is in %s", at)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !there(filepath.Join(dir, namePlaces)) || !slices.Contains(it.Parts, "database") {
		t.Fatal("the places are missing")
	}
	info, err := os.Stat(filepath.Join(KeysDir(r.data), fileKey))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
}

func TestDeletedRowsAreNotInTheCopyOfTheDatabase(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	const secret = "a word that was deleted"
	if _, err := r.st.DB.ExecContext(t.Context(), "INSERT INTO settings (key, value, updated_at) VALUES ('server.name', ?, 1)", secret); err != nil {
		t.Fatal(err)
	}
	copied := func() string {
		at := filepath.Join(t.TempDir(), nameDB)
		if err := copyDB(t.Context(), r.st.DB, at); err != nil {
			t.Fatal(err)
		}
		return text(at)
	}
	if !strings.Contains(copied(), secret) {
		t.Fatal("not a copy")
	}
	if _, err := r.st.DB.ExecContext(t.Context(), "DELETE FROM settings WHERE key = 'server.name'"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(copied(), secret) {
		t.Fatal("a deleted row is still in the copy")
	}
}

func TestAManifestOfAStrangerIsNotBelieved(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.made()
	dir := t.TempDir()
	put(t, filepath.Join(dir, nameManifest), `{"format":3,"id":"bk_aaaaaaaaaaaaaaaa","created":1,"parts":["database","evil"],"trigger":"other","contents":[{"kind":"x"}]}`)
	a := r.area(places.Here)
	for _, id := range []string{"bk_aaaaaaaaaaaaaaaa", "bk_bbbbbbbbbbbbbbbb", "nonsense"} {
		if _, err := r.fake.Backup(t.Context(), a, engine.Source{Folder: dir}, []string{tagID + id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	clear(r.looked)
	r.pumped()
	got := r.items()
	x := got["bk_aaaaaaaaaaaaaaaa"]
	if len(got) != 2 || !slices.Equal(x.Parts, []string{"database"}) || x.Trigger != triggerManual || len(x.Contents) != 0 {
		t.Fatalf("%+v", got)
	}
	if res, err := r.back(t.Context(), x.ID); err == nil || res.Error != TroubleDamaged || there(r.svc.staging()) {
		t.Fatalf("%+v %v", res, err)
	}
}

func (r *rig) forgotten() {
	r.t.Helper()
	if _, err := r.st.DB.ExecContext(r.t.Context(), "DELETE FROM backup_items; DELETE FROM backup_areas; DELETE FROM backup_plans"); err != nil {
		r.t.Fatal(err)
	}
}

func TestBackupsOfAnotherServerAreNotThinnedOut(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	if _, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: presetFull, Schedule: "0 4 * * *", Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	pinned := r.made()
	if _, err := r.Pin(t.Context(), pinned.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		r.made()
	}
	r.pumped()
	before := r.items()
	last := r.made()
	r.forgotten()
	r.restart()
	r.pumped()
	r.made()
	r.pumped()
	for id := range before {
		if got := r.items()[id]; got.Status != itemDone {
			t.Fatalf("%s is gone after the move: %+v", id, got)
		}
	}
	if _, err := r.back(t.Context(), last.ID); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.pumped()
	plan, err := r.Plan(t.Context())
	if err != nil || plan.Preset != presetFull || plan.Schedule != "0 4 * * *" {
		t.Fatalf("%+v %v", plan, err)
	}
	for id, it := range r.items() {
		if _, ok := before[id]; ok && it.Pinned != (id == pinned.ID) {
			t.Errorf("%s: %+v", id, it)
		}
	}
}

func TestNoKeyIsForgottenBeforeTheAreasAreKnown(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*rig) error{
		"change": func(r *rig) error { _, err := r.ChangeKey(t.Context()); return err },
		"over":   func(r *rig) error { _, err := r.StartOver(t.Context(), false); return err },
	} {
		t.Run(name, func(t *testing.T) {
			r := rigged(t)
			it := r.made()
			r.pumped()
			old := r.keyNow()
			r.forgotten()
			if err := errors.Join(r.svc.Forget(), r.Forget(), change(r)); err != nil {
				t.Fatal(err)
			}
			r.pumped()
			r.pumped()
			if k := r.keyNow(); k.Key == old.Key || len(k.Old) != 0 {
				t.Fatal("the change did not end")
			}
			if got := r.items()[it.ID]; (got.Status == itemDone) != (name == "change") {
				t.Fatalf("%+v", got)
			}
			if name == "change" {
				if _, err := r.back(t.Context(), it.ID); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestTheOldKeyGoesWithThePlaceThatWasAway(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.made()
	r.pumped()
	if err := os.Rename(filepath.Join(r.disks.Root, "usb"), filepath.Join(r.disks.Root, "away")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ChangeKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if err := r.RemovePlace(t.Context(), disk); err != nil {
		t.Fatal(err)
	}
	if f, err := r.Key(t.Context()); err != nil || f.Change != nil || len(r.keyNow().Old) != 0 {
		t.Fatalf("%+v %v", f.Change, err)
	}
}

func TestDamageIsNotForgottenWhileAPlaceIsAway(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	disk := r.disk("usb")
	r.made()
	r.pumped()
	row, _, err := r.areaOf(t.Context(), ThingPopcan, disk)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []error{engine.ErrDamaged, engine.ErrPlaceGone, nil} {
		_ = r.note(t.Context(), &row, e)
	}
	if row.Error != string(TroubleDamaged) {
		t.Fatal(row.Error)
	}
}

func TestANewRestoreTakesThePlaceOfTheOneThatWaits(t *testing.T) {
	t.Parallel()
	r, first, _ := stopRig(t)
	if _, err := r.back(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	newer := r.made()
	r.fake.Fail("", enginetest.Restore, engine.ErrFailed)
	if _, err := r.back(t.Context(), newer.ID); err == nil {
		t.Fatal("it was prepared")
	}
	r.restart()
	if st, _ := r.Status(t.Context()); r.numbered() != "after" || st.Pending != "" || st.LastRestore == nil || st.LastRestore.ID != newer.ID {
		t.Fatalf("%+v", st)
	}
}

func TestADatabaseOfANewerServerIsRefused(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	if _, err := r.st.DB.ExecContext(t.Context(), "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, 1)"); err != nil {
		t.Fatal(err)
	}
	if res, err := r.back(t.Context(), r.made().ID); err == nil || res.Error != TroubleNewer {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := checkTree(strange(t, "STARTED"), DefaultLimits); !errors.Is(err, ErrArchive) {
		t.Fatal(err)
	}
}

func strange(t *testing.T, folder string) string {
	t.Helper()
	dir := t.TempDir()
	put(t, filepath.Join(dir, nameManifest), `{"format":3,"id":"bk_aaaaaaaaaaaaaaaa"}`)
	put(t, filepath.Join(dir, nameDB), "SQLite format 3\x00")
	if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
