package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const awayID = "aw_abcdefghjkmnpqrs"

func (r *appRig) folders() []string {
	r.t.Helper()
	all, err := filepath.Glob(filepath.Join(AreasDir(r.data), "app-*"))
	if err != nil {
		r.t.Fatal(err)
	}
	for i := range all {
		all[i] = filepath.Base(all[i])
	}
	return all
}

// puts away as the job of the app does, with the row the copies are known by.
func (r *appRig) puts(app, id, last string) string {
	r.t.Helper()
	var plan string
	err := r.st.Tx(r.t.Context(), func(q *db.Queries) (err error) {
		if plan, err = r.PutAwayApp(r.t.Context(), q, app, spec.AwayOf(id), nil); err != nil {
			return err
		}
		return q.ServerAppAwayPut(r.t.Context(), db.ServerAppAwayPutParams{ID: id, App: app, Title: app, Plan: "p", Was: "running", Copy: last, Days: 90, Until: 100, Kept: "{}"})
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return plan
}

func TestTheCopiesOfAnAppThatWasPutAwayStayAndComeBack(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetFull, []string{far}); err != nil {
		t.Fatal(err)
	}
	r.save("notes", "one", AppOrder{})
	r.pumped()
	r.c.t = r.c.t.Add(24 * time.Hour)
	two := r.save("notes", "two", AppOrder{})
	r.pumped()
	away := spec.AwayOf(awayID)
	plan := r.puts("notes", awayID, two.ID)
	r.pumped()
	st, err := r.AppCopies(ctx, away)
	if err != nil || len(st.Copies) != 2 || len(r.of("notes")) != 0 || !slices.Contains(st.Plan.Places, far) {
		t.Fatalf("%+v %+v %v", st, r.of("notes"), err)
	}
	r.c.t = r.c.t.AddDate(2, 0, 0)
	r.pumped()
	if left := r.of(away); len(left) != 2 {
		t.Fatalf("they are thinned out: %+v", left)
	}

	fresh := r.save("notes", "fresh", AppOrder{})
	r.pumped()
	if now := r.of("notes"); len(now) != 1 || now[0].ID != fresh.ID || len(r.of(away)) != 2 {
		t.Fatalf("%+v %+v", now, r.of(away))
	}
	if err := r.ForgetApp(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if err := r.BringApp(ctx, away, two.ID, r.by(), nil); err != nil || r.text != "two" {
		t.Fatal(r.text, err)
	}
	if err := r.st.Tx(ctx, func(q *db.Queries) error { return r.TakeBackApp(ctx, q, away, "notes", plan) }); err != nil {
		t.Fatal(err)
	}
	st, err = r.AppCopies(ctx, "notes")
	if err != nil || len(st.Copies) != 2 || st.Plan.Preset != presetFull || !slices.Contains(st.Plan.Places, far) || len(r.of(away)) != 0 {
		t.Fatalf("%+v %v", st, err)
	}
	if err := r.BringApp(ctx, "notes", two.ID, r.by(), nil); err != nil || r.text != "two" {
		t.Fatal(r.text, err)
	}
}

func TestAStepThatIsTakenBackLeavesTheCopiesWithTheirApp(t *testing.T) {
	r := withApps(t)
	r.save("notes", "one", AppOrder{})
	stop := errors.New("cut")
	if err := r.st.Tx(t.Context(), func(q *db.Queries) error {
		_, err := r.PutAwayApp(t.Context(), q, "notes", spec.AwayOf(awayID), nil)
		return errors.Join(err, stop)
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if len(r.of("notes")) != 1 || len(r.of(spec.AwayOf(awayID))) != 0 {
		t.Fatalf("%+v", r.of("notes"))
	}
}

func TestACopyGoesToItsOtherPlacesAfterItsAppWasPutAway(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.slice("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{places.Here, far}); err != nil {
		t.Fatal(err)
	}
	one := r.save("notes", "one", AppOrder{})
	if r.state(one.ID, far) == spotDone {
		t.Fatal("it is there already")
	}
	r.puts("notes", awayID, one.ID)
	r.pumped()
	if left := r.of(spec.AwayOf(awayID)); r.state(one.ID, far) != spotDone || len(left) != 1 || len(left[0].Waiting) != 0 || len(r.of("notes")) != 0 {
		t.Fatalf("%s %+v %+v", r.state(one.ID, far), left, r.of("notes"))
	}
}

func TestTheCopiesOfAnAppThatWasPutAwayAreReadBackNowAndThen(t *testing.T) {
	r := withApps(t)
	one := r.save("notes", "one", AppOrder{})
	r.pumped()
	r.puts("notes", awayID, one.ID)
	r.c.t = r.c.t.Add(28 * 24 * time.Hour)
	if _, err := r.Upkeep(t.Context()); err != nil {
		t.Fatal(err)
	}
	row, err := r.appHere(t.Context(), spec.AwayOf(awayID))
	if err != nil || row.CheckedAt != r.c.t.UnixMilli() {
		t.Fatalf("%+v %v", row, err)
	}
	if left := r.of(spec.AwayOf(awayID)); len(left) != 1 {
		t.Fatalf("%+v", left)
	}
}

func TestAnAppThatWasPutAwayIsForgottenAlone(t *testing.T) {
	r := withApps(t)
	one := r.save("notes", "one", AppOrder{})
	r.puts("notes", awayID, one.ID)
	r.save("notes", "fresh", AppOrder{})
	if err := r.ForgetApp(t.Context(), spec.AwayOf(awayID)); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if len(r.of(spec.AwayOf(awayID))) != 0 || len(r.of("notes")) != 1 || len(r.folders()) != 1 {
		t.Fatalf("%+v %v", r.of("notes"), r.folders())
	}
}

// A database that comes from a backup knows its apps that were put away, and no folder of a copy.
func TestAfterARestoreOfPopcanTheCopiesAreStillThoseOfTheAppThatWasPutAway(t *testing.T) {
	r := &appRig{rig: realRig(t)}
	r.with(r.real)
	ctx := t.Context()
	one := r.save("notes", "one", AppOrder{})
	r.puts("notes", awayID, one.ID)
	n := r.follow(true)
	n.pumped()
	away := spec.AwayOf(awayID)
	if len(n.of(away)) != 1 || len(n.of("notes")) != 0 {
		t.Fatalf("%+v %+v", n.of(away), n.of("notes"))
	}
	if err := n.BringApp(ctx, away, one.ID, n.by(), nil); err != nil || n.text != "one" {
		t.Fatal(n.text, err)
	}
	for app := range n.ArrivingApps(ctx) {
		if app == "notes" {
			t.Fatal("it comes back by itself")
		}
	}
	if err := KeepApps(ctx, n.st, n.data, func(string, string) {}); err != nil {
		t.Fatal(err)
	}
	a, err := n.st.Q.ServerAppAwayGet(ctx, awayID)
	if err != nil || a.Until < time.Now().AddDate(0, 0, 89).Unix() {
		t.Fatalf("it has no time left: %+v %v", a, err)
	}
}

// The rows of the copies come from the backup, the apps from what is on this server.
func TestARestoreFromBeforeAnAppWasPutAwayKnowsItsCopiesAgain(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	one := r.save("notes", "one", AppOrder{})
	r.pumped()
	r.puts("notes", awayID, one.ID)
	r.save("wiki", "other", AppOrder{})
	away := spec.AwayOf(awayID)
	for _, s := range []string{"UPDATE backup_areas SET thing = 'app:notes' WHERE thing LIKE 'app:away-%'", "DELETE FROM backup_items", "DELETE FROM backup_plans"} {
		if _, err := r.st.DB.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	r.restart()
	r.pumped()
	if len(r.of(away)) != 1 || len(r.of("notes")) != 0 || len(r.of("wiki")) != 1 {
		t.Fatalf("%+v %+v", r.of(away), r.of("notes"))
	}
	if err := r.BringApp(ctx, away, one.ID, r.by(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestErasingEverythingTakesTheCopiesOfAppsThatWerePutAway(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	one := r.save("notes", "one", AppOrder{})
	r.puts("notes", awayID, one.ID)
	r.save("notes", "fresh", AppOrder{})
	r.save("wiki", "other", AppOrder{})
	for name, of := range map[string]string{"notes-files": spec.AwayOf(awayID), "wiki-files": "wiki"} {
		if err := errors.Join(
			r.st.Q.StoragePlaceAdd(ctx, db.StoragePlaceAddParams{ID: "sto_" + of, Name: of, Kind: "own", State: "ready"}),
			r.st.Q.StorageBucketAdd(ctx, db.StorageBucketAddParams{Name: name, App: of, Slot: "files", Storage: "sto_" + of, Bucket: name}),
		); err != nil {
			t.Fatal(err)
		}
		r.save(spec.BucketOf(name), "files", AppOrder{})
	}
	before := r.folders()
	if err := r.NoteErased(ctx); err != nil {
		t.Fatal(err)
	}
	if len(r.folders()) != 5 {
		t.Fatal("they go before the database is empty")
	}
	for range 2 {
		if err := EraseNoted(r.data); err != nil {
			t.Fatal(err)
		}
	}
	left := r.folders()
	has := func(begins string) bool {
		return slices.ContainsFunc(left, func(n string) bool { return strings.HasPrefix(n, begins) })
	}
	if len(before) != 5 || len(left) != 3 || !has("app-wiki") || !has("app-bucket-wiki-files") || has("app-bucket-notes-files") {
		t.Fatalf("%v %v", before, left)
	}
	if _, err := os.Stat(filepath.Join(r.data, dirBackups, noteErased)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
