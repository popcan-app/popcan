package serverapps_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

// A kind that is built leaves the list and gets a scene.
var (
	moveScenes    []scene
	movesNotBuilt = []serverapps.JobKind{serverapps.Move, serverapps.Reclaim}
)

func TestAMoveThatIsNotBuiltTakesANumberAndLeavesTheAppWhereItIs(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	r.installed(version("1"))
	was := r.row()
	j := did[serverapps.ServerJob](t)(r.m.Move(t.Context(), app, serverapps.ServerAppMove{Machine: attic}, owner))
	if j.From == nil || *j.From != "" || j.To == nil || *j.To != attic {
		t.Fatalf("%+v", j)
	}
	if j = r.ended(j.ID); j.Status != serverapps.JobFailed || j.Code != serverapps.CodeNotBuilt || r.row() != was || far.Data(app) {
		t.Fatalf("%+v %+v", j, r.row())
	}
	next := did[int64](t)(r.st.Q.ServerAppPlacementNext(t.Context(), app))
	if next != was.Placement+2 {
		t.Fatalf("the number of the move was given again: %d after %d", next, was.Placement)
	}
}
