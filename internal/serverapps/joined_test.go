package serverapps_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnAppWithDataOfAnotherVersionDoesNotMove(t *testing.T) {
	t.Parallel()
	r, _, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Stopped), Code: serverapps.CodeCopy, Now: 1, ID: app}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.GoBack(t.Context(), app, owner); !errors.Is(err, serverapps.ErrCopy) {
		t.Error("it goes back:", err)
	}
	if _, err := r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: home}, owner); !errors.Is(err, serverapps.ErrCopy) {
		t.Error("it moves:", err)
	}
}

func TestARestoreWhereTheOldSideLiesKeepsThatFirst(t *testing.T) {
	t.Parallel()
	r, far, _ := moving(t)
	r.ended(moveTo(attic)(r).ID)
	far.Write(app, "newer")
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.box.ShareBackups(far.Fake)
	r.gone(attic)
	j := r.ended(did[serverapps.ServerJob](t)(r.m.Restore(t.Context(), app, serverapps.ServerAppRestore{Copy: r.copies()[0].ID, Machine: home, Keep: true}, owner)).ID)
	r.sound()
	if j.Status != serverapps.JobDone || r.row().Machine != "" || r.box.Text(app) != "newer" || r.copies()[0].Trigger != serverapps.CopyBeforeRestore || len(r.ways()) != 0 {
		t.Fatalf("%+v %+v %q %+v %+v", j, r.row(), r.box.Text(app), r.copies(), r.ways())
	}
}
