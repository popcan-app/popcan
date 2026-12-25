package app

import (
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestEveryRowOfTheListOfTasksSaysHowItGoes(t *testing.T) {
	t.Parallel()
	asked := []db.InboxPendingWorkRow{{Chat: "asks"}, {TaskID: "groceries"}}
	want := map[string]string{"asks": "waiting", "works": "live", "broke": "failed", "rests": "done"}
	for _, r := range chatRows([]agent.Chat{
		{ID: "asks", Status: agent.StatusRunning},
		{ID: "works", Status: agent.StatusRunning},
		{ID: "broke", Status: agent.StatusFailed},
		{ID: "rests", Status: agent.StatusIdle},
	}, asked) {
		if r.State != want[r.ID] || r.Kind != "chat" {
			t.Errorf("chat %s: %+v", r.ID, r)
		}
	}
	for status, state := range map[string]string{
		runs.StatusQueued: "queued", runs.StatusRunning: "live", runs.StatusWaiting: "waiting", runs.StatusDone: "done",
		runs.StatusCancelled: "stopped", runs.StatusFailed: "failed", runs.StatusTimedOut: "failed",
	} {
		r := runRows([]db.RecentRunsRow{{ID: "r", Ref: "shop#list", Skill: "shop", Status: status, QueuedAt: 5}}, asked, nil)[0]
		if r.State != state || r.Title != "shop#list" || r.Skill != "shop" || r.At != 5 || r.Task != "" {
			t.Errorf("%s: %+v", status, r)
		}
	}
	r := runRows([]db.RecentRunsRow{{ID: "r", Ref: "shop#list", TaskID: "groceries", Status: runs.StatusRunning}}, asked, map[string]string{"groceries": "Order groceries"})[0]
	if r.State != "waiting" || r.Title != "Order groceries" || r.Task != "groceries" {
		t.Errorf("%+v", r)
	}
	if r := runRows([]db.RecentRunsRow{{ID: "r", Ref: "shop#list", TaskID: "gone"}}, nil, nil)[0]; r.Task != "" || r.Title != "shop#list" {
		t.Errorf("a run of a task that is gone: %+v", r)
	}
}

func TestTheListOfTasksKeepsWhatStillGoesOn(t *testing.T) {
	t.Parallel()
	got := latest([]shell.RecentTask{
		{ID: "old", State: "waiting", At: 1}, {ID: "a", State: "done", At: 5}, {ID: "b", State: "failed", At: 7}, {ID: "c", State: "live", At: 6},
	}, 3)
	ids := make([]string, 0, len(got))
	for _, x := range got {
		ids = append(ids, x.ID)
	}
	if !slices.Equal(ids, []string{"b", "c", "old"}) {
		t.Fatal(ids)
	}
	if len(latest(nil, 3)) != 0 {
		t.Fatal("rows out of nothing")
	}
}

func TestThePhoneAndTheDiskInAWord(t *testing.T) {
	t.Parallel()
	for want, d := range map[string]fleet.Device{
		"on": {State: devices.Running, Connected: true}, "failed": {State: devices.Running}, "starting": {State: devices.Running, Booting: true}, "off": {State: devices.Stopped},
	} {
		if got := phoneState(d); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if phoneState(fleet.Device{State: devices.Starting}) != "starting" || phoneState(fleet.Device{State: devices.Failed}) != "failed" {
		t.Error("a phone that did not start")
	}
	if lowSpace(0, 0, 85) || lowSpace(100, 16, 85) || !lowSpace(100, 15, 85) {
		t.Error("low space")
	}
}

func TestAnOldRunThatStillWaitsStaysAmongTheTasks(t *testing.T) {
	t.Parallel()
	e := newAccessEnv(t)
	insert := func(id, status string, at int64) {
		if err := e.a.Store.Q.InsertRun(t.Context(), db.InsertRunParams{ID: id, Ref: "parcel#plain", Skill: "parcel", Function: "plain", CallerKind: "owner", Status: status, QueuedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	insert("old", runs.StatusWaiting, 1)
	for i := range recentRead + 5 {
		insert("done"+strconv.Itoa(i), runs.StatusDone, int64(i+2))
	}
	var st shell.Status
	if c := e.do(e.owner, http.MethodGet, "/api/v1/shell", "", &st); c != http.StatusOK || len(st.Tasks) != recentShown {
		t.Fatal(c, st.Tasks)
	}
	if last := st.Tasks[recentShown-1]; last.ID != "old" || last.State != "waiting" {
		t.Fatalf("%+v", st.Tasks)
	}
}

func TestOnlyTheOwnerGetsTheListOfTasks(t *testing.T) {
	t.Parallel()
	e := newAccessEnv(t)
	e.approve()
	if _, err := e.a.Agents.Agent.Create(t.Context(), "Find a train", "chat", ""); err != nil {
		t.Fatal(err)
	}
	var run runs.SkillRun
	if c := e.do(e.owner, http.MethodPost, "/api/v1/skills/parcel/functions/plain/run", `{"waitMs":10000}`, &run); c != http.StatusOK {
		t.Fatal(c)
	}
	var st shell.Status
	if c := e.do(e.owner, http.MethodGet, "/api/v1/shell", "", &st); c != http.StatusOK || len(st.Tasks) != 2 || st.TasksFailed {
		t.Fatal(c, st.Tasks)
	}
	for _, x := range st.Tasks {
		if x.Kind == "chat" && x.Title != "Find a train" || x.Kind == "run" && (x.ID != run.ID || x.Title != "parcel#plain") {
			t.Errorf("%+v", x)
		}
	}
	_, token := e.token("shell.read", "skills.*", "agent.*")
	st = shell.Status{}
	if c := e.do(token, http.MethodGet, "/api/v1/shell", "", &st); c != http.StatusOK || len(st.Tasks) != 0 {
		t.Fatal(c, st.Tasks)
	}
}
