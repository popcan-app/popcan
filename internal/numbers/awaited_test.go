package numbers

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestOnlyTheOwnerListsAwaitedCalls(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	e.set.set(KeyReadSMS, ReadEverything)
	_, line := connectTwilio(t, e)
	for id, wait := range map[string]string{"tc_1": "", "tc_2": "cw_1"} {
		if err := e.svc.st.Q.CallLogInsert(ctx, db.CallLogInsertParams{ID: id, LineID: line.ID, Peer: "+15550199", Direction: "in", Status: "missed", At: 1, Wait: wait}); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := e.svc.Calls(ctx, ownerView, 0); err != nil || len(l) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := e.svc.Calls(ctx, Viewer{TokenID: "tok1"}, 0); err != nil || len(l) != 1 || l[0].ID != "tc_1" {
		t.Fatalf("%+v %v", l, err)
	}
}
