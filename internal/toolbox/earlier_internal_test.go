package toolbox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type oneRepair struct{ Repairs }

func (oneRepair) Earlier(context.Context, string) []RepairState {
	return []RepairState{{ID: "rep_0", Status: "unfixed", Verdict: &RepairVerdict{Cause: "The list moved"}}}
}

func TestABundleNamesEarlierRepairsToTheOwnersAgentOnly(t *testing.T) {
	t.Parallel()
	d := Deps{Repairs: oneRepair{}}
	for _, c := range []struct {
		caller Caller
		want   int
	}{{Caller{Kind: "agent"}, 1}, {Caller{Kind: "owner"}, 1}, {Caller{Kind: "agent", Client: "tok_1"}, 0}, {Caller{Kind: "token"}, 0}} {
		var got struct {
			EarlierRepairs []RepairState
			Failure        string
		}
		if err := json.Unmarshal(d.withEarlier(t.Context(), c.caller, "shop#sync", []byte(`{"failure":"gone"}`)), &got); err != nil || got.Failure != "gone" || len(got.EarlierRepairs) != c.want {
			t.Errorf("%+v: %+v %v", c.caller, got, err)
		}
	}
}

type longRepairs struct{ Repairs }

func (longRepairs) Earlier(context.Context, string) []RepairState {
	long := strings.Repeat("я", 1000)
	return []RepairState{
		{ID: "rep_2", Verdict: &RepairVerdict{Cause: long, Evidence: long, Tried: long, Next: long}},
		{ID: "rep_1", Verdict: &RepairVerdict{Cause: long, Evidence: long, Tried: long, Next: long}},
	}
}

func TestLongEarlierRepairsLeaveRoomForTheFailure(t *testing.T) {
	t.Parallel()
	const bundle = `{"failure":"gone"}`
	out := Deps{Repairs: longRepairs{}}.withEarlier(t.Context(), Caller{Kind: "agent"}, "shop#sync", []byte(bundle))
	if len(out) > maxEarlierRepairs+len(bundle)+len(`"earlierRepairs":,`) || !json.Valid(out) || !strings.Contains(string(out), "rep_2") {
		t.Fatalf("%d bytes: %s", len(out), out)
	}
}
