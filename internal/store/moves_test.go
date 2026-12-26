package store

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAWayBackEndsAndANewPlacementIsNeverLower(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	n := must[int64](t)
	put := func(job string, left int64) {
		did(t, q.WayBackPut(ctx, db.WayBackPutParams{Job: job, Thing: "app:notes", Kind: "move", Machine: "m1", Placement: left, LeftAt: left, DeleteAt: left + 10}))
	}
	put("j1", 1)
	put("j2", 5)
	put("j2", 9)
	at := func(now int64) (db.WaysBack, error) {
		return q.WayBackNewest(ctx, db.WayBackNewestParams{Thing: "app:notes", Now: now})
	}
	if w := must[db.WaysBack](t)(at(6)); w.Job != "j2" || w.LeftAt != 5 {
		t.Fatalf("%+v", w)
	}
	_, err := at(15)
	none(t, err)
	if due := must[[]db.WaysBack](t)(q.WaysBackDue(ctx, 11)); len(due) != 1 || due[0].Job != "j1" {
		t.Fatalf("%+v", due)
	}
	if n(q.WaysBackLost(ctx, "m1")) != 2 {
		t.Fatal("a machine that is gone still has a way back")
	}
	move := db.ServerAppMoveParams{Machine: "m2", Placement: 1, ID: "notes", Was: 1}
	if n(q.ServerAppMove(ctx, move)) != 0 {
		t.Fatal("an app moved without a new number")
	}
	move.Placement = 3
	if n(q.ServerAppMove(ctx, move)) != 1 || n(q.ServerAppMove(ctx, move)) != 0 {
		t.Fatal("a move is done once")
	}
}

func TestANumberOfThePhoneIsGivenOnce(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	did(t, q.CreateDevice(ctx, db.CreateDeviceParams{ID: "phone", Name: "Phone", Kind: "phone", Identity: "{}", SidecarToken: "t", CreatedAt: 1, UpdatedAt: 1}))
	placed := must[db.PhonePlacedRow](t)
	n, was := must[int64](t), placed(q.PhonePlaced(ctx, "phone")).Placement
	first, second := n(q.PhonePlacementNext(ctx, "phone")), n(q.PhonePlacementNext(ctx, "phone"))
	if first <= was || second != first+1 {
		t.Fatal(was, first, second)
	}
	if n(q.PhoneMove(ctx, db.PhoneMoveParams{Machine: "m1", Placement: first, ID: "phone", Was: was})) != 1 {
		t.Fatal("not moved")
	}
	if n(q.PhoneLost(ctx, "m1")) != 1 || placed(q.PhonePlaced(ctx, "phone")).Placement != second+1 {
		t.Fatal("a phone that is lost got a number that was given before")
	}
}

func TestARestoreKeepsTheNumbersThatWereGiven(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	did(t, q.CreateDevice(ctx, db.CreateDeviceParams{ID: "phone", Name: "Phone", Kind: "phone", Identity: "{}", SidecarToken: "t", CreatedAt: 1, UpdatedAt: 1}))
	did(t, q.PhoneKeep(ctx, db.PhoneKeepParams{Machine: "m1", Placement: 2, Last: 5, ID: "phone"}))
	if n := must[int64](t)(q.PhonePlacementNext(ctx, "phone")); n != 6 {
		t.Fatal(n)
	}
}
