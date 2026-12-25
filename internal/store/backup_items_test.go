package store

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func backupRows(t *testing.T) *db.Queries {
	t.Helper()
	s, err := Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.Q
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func did(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func backupItem(id, status string, at int64) db.BackupItemPutParams {
	return db.BackupItemPutParams{ID: id, Thing: "popcan", Trigger: "schedule", Status: status, CreatedAt: at, Parts: "[]", Contents: "[]"}
}

func TestBackupItemsArePagedAndKeepTheirPins(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	for i := range 5 {
		did(t, q.BackupItemPut(ctx, backupItem(fmt.Sprintf("b%d", i), "done", int64(100+i/2))))
	}
	other := backupItem("other", "done", 200)
	other.Thing = "phone"
	did(t, q.BackupItemPut(ctx, other))
	var got []string
	at, id := int64(math.MaxInt64), ""
	for {
		page := must[[]db.BackupItem](t)(q.BackupItemPage(ctx, db.BackupItemPageParams{Thing: "popcan", BeforeAt: at, BeforeID: id, Lim: 2}))
		if len(page) == 0 {
			break
		}
		for _, b := range page {
			got = append(got, b.ID)
			at, id = b.CreatedAt, b.ID
		}
	}
	if !slices.Equal(got, []string{"b4", "b3", "b2", "b1", "b0"}) {
		t.Fatal(got)
	}
	if n := must[int64](t)(q.BackupItemPin(ctx, db.BackupItemPinParams{Pinned: 1, ID: "b1"})); n != 1 {
		t.Fatal(n)
	}
	again := backupItem("b1", "done", 100)
	again.Size = 7
	did(t, q.BackupItemPut(ctx, again))
	if b := must[db.BackupItem](t)(q.BackupItemGet(ctx, "b1")); b.Pinned != 1 || b.Size != 7 {
		t.Fatalf("%+v", b)
	}
	if n := must[int64](t)(q.BackupItemLastPlanned(ctx, "popcan")); n != 102 {
		t.Fatal(n)
	}
	if n := must[int64](t)(q.BackupItemLastPlanned(ctx, "none")); n != 0 {
		t.Fatal(n)
	}
}

func TestBackupItemsEnd(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	for i, status := range []string{"running", "running", "failed", "failed", "done"} {
		did(t, q.BackupItemPut(ctx, backupItem(fmt.Sprintf("b%d", i), status, int64(i))))
	}
	must[int64](t)(q.BackupItemPin(ctx, db.BackupItemPinParams{Pinned: 1, ID: "b2"}))
	must[int64](t)(q.BackupItemEnd(ctx, db.BackupItemEndParams{Status: "failed", FinishedAt: 9, Error: "no-space", ID: "b0"}))
	if n := must[int64](t)(q.BackupItemsCut(ctx, 10)); n != 1 {
		t.Fatal(n)
	}
	if b := must[db.BackupItem](t)(q.BackupItemGet(ctx, "b0")); b.Error != "no-space" || b.FinishedAt != 9 {
		t.Fatalf("%+v", b)
	}
	if b := must[db.BackupItem](t)(q.BackupItemGet(ctx, "b1")); b.Status != "failed" || b.Error != "interrupted" || b.FinishedAt != 10 {
		t.Fatalf("%+v", b)
	}
	if n := must[int64](t)(q.BackupItemsForget(ctx, 4)); n != 3 {
		t.Fatalf("%d failed ones went, want all but the pinned and the finished", n)
	}
	if left := must[[]db.BackupItem](t)(q.BackupItemsDone(ctx, db.BackupItemsDoneParams{Thing: "popcan", Limit: 10})); len(left) != 1 || left[0].ID != "b4" {
		t.Fatalf("%+v", left)
	}
}

func TestBackupSpotsFollowTheirAreaAndTheirBackup(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	area := db.BackupAreaPutParams{ID: "a1", Thing: "popcan", Place: "nas", Name: "popcan"}
	did(t, q.BackupAreaPut(ctx, area))
	here := db.BackupAreaPutParams{ID: "a2", Thing: "popcan", Place: "here", Name: "popcan"}
	did(t, q.BackupAreaPut(ctx, here))
	second := here
	second.ID, second.Name = "a3", "popcan-2"
	if q.BackupAreaPut(ctx, second) == nil {
		t.Fatal("a place has two areas for new backups")
	}
	second.Old = 1
	did(t, q.BackupAreaPut(ctx, second))
	for _, id := range []string{"b1", "b2"} {
		did(t, q.BackupItemPut(ctx, backupItem(id, "done", 1)))
		for a, state := range map[string]string{"a1": "waiting", "a2": "done"} {
			did(t, q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: id, AreaID: a, State: state}))
		}
	}
	did(t, q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: "b1", AreaID: "a2", State: "damaged", Snapshot: "s"}))
	area.Error, area.Bytes = "away", 5
	did(t, q.BackupAreaPut(ctx, area))
	spots := must[[]db.BackupSpotsOfRow](t)(q.BackupSpotsOf(ctx, []string{"b1", "b2"}))
	if len(spots) != 4 || spots[0].Place != "here" || spots[0].State != "damaged" || spots[1].Place != "nas" || spots[1].State != "waiting" {
		t.Fatalf("a changed area lost its backups: %+v", spots)
	}
	areas := must[[]db.BackupAreasRow](t)(q.BackupAreas(ctx, "popcan"))
	if len(areas) != 3 || areas[0].ID != "a2" || areas[0].Good != 1 || areas[0].Damaged != 1 || areas[1].ID != "a3" || areas[2].Error != "away" {
		t.Fatalf("%+v", areas)
	}
	must[int64](t)(q.BackupAreaDelete(ctx, "a1"))
	must[int64](t)(q.BackupSpotDelete(ctx, db.BackupSpotDeleteParams{BackupID: "b1", AreaID: "a2"}))
	did(t, q.BackupItemPut(ctx, backupItem("b3", "failed", 1)))
	if n := must[int64](t)(q.BackupItemsLost(ctx, "popcan")); n != 1 {
		t.Fatalf("%d backups lie nowhere, want b1", n)
	}
	did(t, q.BackupSpotsClear(ctx, "a2"))
	if left := must[[]db.BackupSpot](t)(q.BackupSpotsIn(ctx, "a2")); len(left) != 0 {
		t.Fatalf("%+v", left)
	}
	did(t, q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: "b2", AreaID: "a2", State: "done"}))
	must[int64](t)(q.BackupItemDelete(ctx, "b2"))
	if left := must[[]db.BackupSpot](t)(q.BackupSpotsIn(ctx, "a2")); len(left) != 0 {
		t.Fatalf("%+v", left)
	}
}

func TestABackupPlanIsReplacedWhole(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	did(t, q.BackupPlanPut(ctx, db.BackupPlanPutParams{Thing: "popcan", Preset: "full", Cron: "0 18 * * *", KeepDaily: 7, KeepMonthly: 6, CheckEvery: "week", CheckParts: 8, TrialEvery: "month", Places: `["here"]`}))
	did(t, q.BackupPlanPut(ctx, db.BackupPlanPutParams{Thing: "popcan", Preset: "light", Cron: "0 6 * * *", KeepDaily: 7, Places: `["here","nas"]`}))
	if p := must[db.BackupPlan](t)(q.BackupPlanGet(ctx, "popcan")); p.Preset != "light" || p.KeepMonthly != 0 || p.TrialEvery != "" || p.Places != `["here","nas"]` {
		t.Fatalf("%+v", p)
	}
}
