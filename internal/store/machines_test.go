package store

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func machine(t *testing.T, q *db.Queries, id, address string, at int64) {
	t.Helper()
	did(t, q.MachineAdd(t.Context(), db.MachineAddParams{ID: id, Name: id, PublicKey: "key " + id, Address: address, Facts: "{}", Networks: "{}", Now: at}))
}

func TestTheMachineOfPopcanStaysAndAnotherIsRemovedForGood(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	machine(t, q, "main", "10.77.0.1", 1)
	machine(t, q, "attic", "10.77.0.2", 2)
	did(t, q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: "main", KeySecret: "s1"}))
	if n(q.MachineLeave(ctx, "main")) != 0 || n(q.MachineRemove(ctx, db.MachineRemoveParams{RemovedAt: 5, ID: "main"})) != 0 {
		t.Fatal("the machine of Popcan can be removed")
	}
	if n(q.MachineExitSet(ctx, db.MachineExitSetParams{ExitOn: 1, ID: "attic"})) != 1 || n(q.MachineLeave(ctx, "attic")) != 1 {
		t.Fatal("it does not leave")
	}
	if m := must[db.Machine](t)(q.MachineGet(ctx, "attic")); m.State != "leaving" || m.ExitOn != 0 {
		t.Fatalf("%+v", m)
	}
	if n(q.MachineExitSet(ctx, db.MachineExitSetParams{ExitOn: 1, ID: "attic"})) != 0 || n(q.MachineRemove(ctx, db.MachineRemoveParams{RemovedAt: 5, ID: "attic"})) != 1 {
		t.Fatal("a machine that leaves")
	}
	if _, err := q.MachineGet(ctx, "attic"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if m := must[db.Machine](t)(q.MachineOfKey(ctx, "key attic")); m.State != "removed" {
		t.Fatalf("its key is forgotten: %+v", m)
	}
	if q.MachineAdd(ctx, db.MachineAddParams{ID: "again", PublicKey: "key attic", Address: "10.77.0.3"}) == nil {
		t.Fatal("a removed machine joined again")
	}
	if got := must[[]string](t)(q.MachineAddressesTaken(ctx, 4)); !slices.Equal(got, []string{"10.77.0.1", "10.77.0.2"}) {
		t.Fatal("its address is free at once", got)
	}
	if got := must[[]string](t)(q.MachineAddressesTaken(ctx, 5)); !slices.Equal(got, []string{"10.77.0.1"}) {
		t.Fatal(got)
	}
	machine(t, q, "cellar", "10.77.0.2", 9)
	if q.MachineAdd(ctx, db.MachineAddParams{ID: "x", PublicKey: "x", Address: "10.77.0.2"}) == nil {
		t.Fatal("two machines have one address")
	}
	if list := must[[]db.Machine](t)(q.MachineList(ctx)); len(list) != 2 || list[0].ID != "main" || list[1].ID != "cellar" {
		t.Fatalf("%+v", list)
	}
}

func TestWhatAMachineSaidLastStays(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	machine(t, q, "attic", "10.77.0.2", 2)
	n(q.MachineSaid(ctx, db.MachineSaidParams{Facts: "f1", Networks: "n1", SeenAt: 10, ID: "attic"}))
	n(q.MachineSaid(ctx, db.MachineSaidParams{Facts: "f2", SeenAt: 8, ID: "attic"}))
	if m := must[db.Machine](t)(q.MachineGet(ctx, "attic")); m.Facts != "f2" || m.Networks != "n1" || m.SeenAt != 10 {
		t.Fatalf("%+v", m)
	}
	tell := func(at int64) int64 { return n(q.MachineTold(ctx, db.MachineToldParams{ToldAt: at, ID: "attic"})) }
	if tell(20) != 1 || tell(21) != 0 || tell(0) != 1 || tell(0) != 0 {
		t.Fatal("it is told once that a machine is away and once that it is back")
	}
}

func TestACodeLetsOneMachineIn(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	add := func(id string, until int64) {
		did(t, q.MachineCodeAdd(ctx, db.MachineCodeAddParams{ID: id, PublicKey: "key " + id, Address: "10.77.200." + id, CreatedAt: 1, ExpiresAt: until}))
	}
	add("1", 100)
	add("2", 50)
	use := func(id, machine string, now int64) int64 {
		return n(q.MachineCodeUse(ctx, db.MachineCodeUseParams{Machine: machine, Now: now, PublicKey: "key " + id}))
	}
	if use("2", "m1", 50) != 0 || use("1", "m1", 50) != 1 || use("1", "m2", 51) != 0 {
		t.Fatal("a code is used once, and only in its time")
	}
	if c := must[db.MachineCode](t)(q.MachineCodeOfKey(ctx, "key 1")); c.Machine != "m1" || c.UsedAt != 50 {
		t.Fatalf("%+v", c)
	}
	if live := must[[]db.MachineCode](t)(q.MachineCodesLive(ctx, 50)); len(live) != 1 || live[0].ID != "1" {
		t.Fatalf("%+v", live)
	}
	if n(q.MachineCodeDrop(ctx, "1")) != 0 || n(q.MachineCodeDrop(ctx, "2")) != 1 {
		t.Fatal("a used code is no longer the owner's to take back")
	}
	did(t, q.MachineCodesDropOf(ctx, "m1"))
	if live := must[[]db.MachineCode](t)(q.MachineCodesLive(ctx, 0)); len(live) != 0 {
		t.Fatalf("%+v", live)
	}
}

func TestOnlyAPhoneThatIsNotMadeIsPlaced(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	did(t, q.CreateDevice(ctx, db.CreateDeviceParams{ID: "phone", Name: "Phone", Kind: "phone", State: "stopped", Identity: "{}"}))
	place := func(machine string) int64 {
		return n(q.PhonePlace(ctx, db.PhonePlaceParams{Machine: machine, ID: "phone"}))
	}
	at := func() db.PhonePlacedRow { return must[db.PhonePlacedRow](t)(q.PhonePlaced(ctx, "phone")) }
	if p := at(); p.Machine != "" || p.Placement != 1 {
		t.Fatalf("%+v", p)
	}
	if place("attic") != 1 || place("attic") != 0 || place("") != 1 || place("attic") != 1 {
		t.Fatal("not placed")
	}
	if p := at(); p.Machine != "attic" || p.Placement != 4 {
		t.Fatalf("a placement grows on the way back too: %+v", p)
	}
	did(t, q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: "d1", ID: "phone"}))
	if place("") != 0 {
		t.Fatal("a phone with data was moved")
	}
}

func TestTheLoginsAPhoneElsewhereAskedFor(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	machine(t, q, "attic", "10.77.0.2", 2)
	ask := func(entry, target string, now int64) {
		did(t, q.PhoneFillAsk(ctx, db.PhoneFillAskParams{Machine: "attic", Entry: entry, Target: target, AskedAt: now}))
	}
	count := func(since int64) int64 {
		return n(q.PhoneFillsCount(ctx, db.PhoneFillsCountParams{Machine: "attic", Since: since}))
	}
	ask("shop", "app:a", 10)
	ask("shop", "site:b", 11)
	ask("bank", "app:c", 12)
	if count(9) != 2 || count(11) != 1 {
		t.Fatal("different logins are counted, not questions")
	}
	done := db.PhoneFillDoneParams{FilledAt: 13, Machine: "attic", Entry: "shop", Target: "app:a"}
	if n(q.PhoneFillDone(ctx, done)) != 0 {
		t.Fatal("filled in before the owner said yes")
	}
	n(q.PhoneFillAllow(ctx, db.PhoneFillAllowParams{AllowedAt: 12, Machine: "attic", Entry: "shop", Target: "app:a"}))
	if n(q.PhoneFillDone(ctx, done)) != 0 || n(q.PhoneFillSent(ctx, db.PhoneFillSentParams{SentAt: 13, Machine: "attic", Entry: "shop", Target: "app:a"})) != 1 {
		t.Fatal("filled in before it was sent")
	}
	if n(q.PhoneFillDone(ctx, done)) != 1 {
		t.Fatal("not filled in after a yes")
	}
	ask("shop", "app:a", 20)
	if f := must[db.PhoneFill](t)(q.PhoneFillGet(ctx, db.PhoneFillGetParams{Machine: "attic", Entry: "shop", Target: "app:a"})); f.AllowedAt != 12 || f.AskedAt != 20 {
		t.Fatalf("a yes does not last: %+v", f)
	}
	stop := func(at int64) int64 {
		return n(q.MachineFillsStop(ctx, db.MachineFillsStopParams{FillsStoppedAt: at, ID: "attic"}))
	}
	if stop(21) != 1 || stop(22) != 0 {
		t.Fatal("it stops once")
	}
	n(q.MachineFillsAllow(ctx, db.MachineFillsAllowParams{FillsFrom: 23, ID: "attic"}))
	if count(9) != 0 || must[db.Machine](t)(q.MachineGet(ctx, "attic")).FillsStoppedAt != 0 {
		t.Fatal("the count begins anew after the owner goes on")
	}
	if l := must[[]db.PhoneFill](t)(q.PhoneFillsSince(ctx, db.PhoneFillsSinceParams{Machine: "attic", AskedAt: 9})); len(l) != 3 || l[0].AskedAt != 20 {
		t.Fatalf("%+v", l)
	}
	did(t, q.PhoneFillsForget(ctx, "attic"))
	if count(0) != 0 {
		t.Fatal("not forgotten")
	}
}

func TestAMachineStaysUntilTheFoldersOfAnAppThatWasPutAwayAreGone(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	machine(t, q, "main", "10.77.0.1", 1)
	machine(t, q, "attic", "10.77.0.2", 2)
	did(t, q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: "main", KeySecret: "s1"}))
	did(t, q.ServerAppAwayPut(ctx, db.ServerAppAwayPutParams{ID: "aw_1", App: "notes", Machine: "attic", Way: "out", Job: "j1", Kept: "{}"}))
	if n(q.MachineLeave(ctx, "attic")) != 0 {
		t.Fatal("it leaves with the folders of the app")
	}
	if n(q.ServerAppAwayOver(ctx, "j1")) != 1 || n(q.MachineLeave(ctx, "attic")) != 1 {
		t.Fatal("it does not leave")
	}
}
