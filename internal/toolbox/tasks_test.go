package toolbox_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

type approvedOnly struct{}

func (approvedOnly) Authorize(_ context.Context, _ skills.Caller, slug, name string) (skills.Grant, error) {
	if slug+"#"+name != "offers#refresh" {
		return skills.Grant{}, skills.ErrNotApproved
	}
	return skills.Grant{}, nil
}

func (approvedOnly) EditedBy(string) (workspace.Lease, bool) { return workspace.Lease{}, false }

func (approvedOnly) Ready(context.Context, skills.Caller, string) error { return nil }

func (approvedOnly) TokenPrincipal(_ context.Context, id string) (auth.Principal, error) {
	return auth.Principal{Kind: "token", TokenID: id, Scopes: []string{"tasks.write", "agent.chat"}}, nil
}

type noRuns struct{}

func (noRuns) Submit(context.Context, runs.Request) (runs.SkillRun, error) {
	return runs.SkillRun{}, nil
}
func (noRuns) Active() (running, queued []runs.SkillRun) { return nil, nil }

type notice struct {
	who, task, change string
}

func TestTaskTools(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := tasks.New(st.Q, noRuns{}, tasks.Access{Skills: approvedOnly{}, Tokens: approvedOnly{}, Agent: func(context.Context) []string { return []string{"tasks.write"} }}, time.Now, time.UTC)
	var notices []notice
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Tasks: svc, TaskNotice: func(_ context.Context, c toolbox.Caller, tk tasks.Task, change string) {
		notices = append(notices, notice{c.Kind, tk.ID, change})
	}})
	if err != nil {
		t.Fatal(err)
	}
	ag := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent", Can: scopes("tasks.write")}
	tok := toolbox.Caller{Kind: "token", ID: "tok_1", Label: "MCP client", Can: scopes("tasks.write")}
	ctx := chatref.With(t.Context(), chatref.Ref{Chat: "chat_1", Agent: "Claude Code", Connection: "conn_1"})
	call := func(c toolbox.Caller, name, args string) (string, error) {
		res, err := box.Call(ctx, c, name, json.RawMessage(args))
		return res.Text, err
	}

	text, err := call(ag, "tasks_schedule", `{"name":"Offers","skill":"offers#refresh","cron":"0 8 * * *"}`)
	var made tasks.Task
	if err != nil || json.Unmarshal([]byte(text), &made) != nil || made.Agent != "agent:builtin" || made.AgentLabel != "Claude Code" || made.Connection != "conn_1" || !made.Enabled || made.Kind != "script" {
		t.Fatalf("%v %s", err, text)
	}
	if _, err := call(ag, "tasks_schedule", `{"name":"Morning","prompt":"Check the new offers","event":"server-started"}`); err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]error{
		`{"name":"Draft","skill":"offers#draft","cron":"@daily"}`:                       skills.ErrNotApproved,
		`{"name":"Often","skill":"offers#refresh","cron":"*/5 * * * *"}`:                tasks.ErrTooOften,
		`{"name":"Both","skill":"offers#refresh","prompt":"x","cron":"@daily"}`:         toolbox.ErrArgs,
		`{"name":"Neither","cron":"@daily"}`:                                            toolbox.ErrArgs,
		`{"name":"Two triggers","prompt":"x","cron":"@daily","event":"server-started"}`: tasks.ErrInvalid,
	} {
		if _, err := call(ag, "tasks_schedule", args); !errors.Is(err, want) || toolbox.Message(err) == "the tool failed" {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := call(tok, "tasks_schedule", `{"name":"Mine","prompt":"x","event":"apk-installed"}`); err != nil {
		t.Fatal(err)
	}
	var listed []tasks.Task
	text, _ = call(tok, "tasks_list", `{}`)
	if json.Unmarshal([]byte(text), &listed) != nil || len(listed) != 1 || listed[0].TokenID != "tok_1" {
		t.Fatalf("a token saw others' schedules: %s", text)
	}
	text, _ = call(ag, "tasks_list", `{}`)
	if json.Unmarshal([]byte(text), &listed) != nil || len(listed) != 2 {
		t.Fatalf("the agent's schedules: %s", text)
	}
	if _, err := call(tok, "tasks_remove", `{"id":"`+made.ID+`"}`); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("a token removed the agent's schedule: %v", err)
	}
	if _, err := call(tok, "tasks_schedule", `{"id":"`+made.ID+`","name":"Mine now","prompt":"x","event":"apk-installed"}`); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("a token changed the agent's schedule: %v", err)
	}
	if _, err := svc.SetEnabled(ctx, auth.Principal{Kind: "owner"}, made.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := call(ag, "tasks_schedule", `{"id":"`+made.ID+`","name":"Offers","skill":"offers#refresh","cron":"30 8 * * *"}`); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, made.ID); got.Cron != "30 8 * * *" || got.Enabled || got.Agent != "agent:builtin" {
		t.Errorf("changed: %+v", got)
	}
	if _, err := call(ag, "tasks_remove", `{"id":"`+made.ID+`"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, made.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Error("not removed")
	}
	owner := toolbox.Caller{Kind: "owner", ID: "owner"}
	if _, err := call(owner, "tasks_schedule", `{"name":"Owner's","prompt":"x","event":"apk-installed"}`); err != nil {
		t.Fatal(err)
	}
	want := []notice{{"agent", made.ID, toolbox.TaskAdded}, {"agent", "", toolbox.TaskAdded}, {"token", "", toolbox.TaskAdded}, {"agent", made.ID, toolbox.TaskChanged}, {"agent", made.ID, toolbox.TaskRemoved}}
	if len(notices) != len(want) {
		t.Fatalf("notices: %+v", notices)
	}
	for i, n := range notices {
		if n.who != want[i].who || n.change != want[i].change || want[i].task != "" && n.task != want[i].task {
			t.Errorf("notice %d: %+v", i, n)
		}
	}
	ext := chatref.With(t.Context(), chatref.Ref{Chat: "chat_2", Agent: "Codex", Connection: "ext_codex", External: true})
	res, err := box.Call(ext, ag, "tasks_schedule", json.RawMessage(`{"name":"x","prompt":"x","event":"apk-installed"}`))
	var byExt tasks.Task
	if err != nil || json.Unmarshal([]byte(res.Text), &byExt) != nil || byExt.Connection != "ext_codex" || byExt.AgentLabel != "Codex" {
		t.Errorf("an external agent's prompt schedule: %v %s", err, res.Text)
	}
	if _, err := box.Call(ctx, toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("tasks.read")}, "tasks_schedule", json.RawMessage(`{"name":"x","prompt":"x","event":"apk-installed"}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Error("scheduled without tasks.write", err)
	}

	for _, step := range []struct {
		args string
		want bool
	}{{"", false}, {`,"leaveOpen":true`, true}, {"", true}, {`,"leaveOpen":false`, false}} {
		text, err := call(ag, "tasks_schedule", `{"id":"`+byExt.ID+`","name":"Offers","skill":"offers#refresh","cron":"0 8 * * *"`+step.args+`}`)
		var got tasks.Task
		if err != nil || json.Unmarshal([]byte(text), &got) != nil || got.LeaveOpen != step.want {
			t.Fatalf("leaveOpen after %q: %v %s", step.args, err, text)
		}
	}
}

func TestToolsOfATask(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), time.Now)
	t.Cleanup(func() { _ = data.Close() })
	hide := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("hunter2"), []byte("***")) }
	sk := skills.New(skills.MemoryRepo(time.Now), st.Q, runnertest.New(t), skills.Deps{Data: data, Hide: hide}, time.Now)
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Skills: sk, Data: data, Tasks: tasks.New(st.Q, noRuns{}, tasks.Access{}, time.Now, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	all := scopes("data.read", "data.write")
	ofTask := func(id string) toolbox.Caller {
		return toolbox.Caller{Kind: "agent", ID: "builtin", Task: id, Can: all}
	}
	names := []string{"task_snapshots", "task_snapshot_save", "task_sql"}
	for who, c := range map[string]toolbox.Caller{
		"a chat that is no task": {Kind: "agent", ID: "builtin", Can: all},
		"the owner":              {Kind: "owner"},
		"a token":                {Kind: "token", ID: "tok_1", Can: all},
		"a lite chat":            {Kind: "agent", ID: "builtin", Task: "task_A", Lite: true, Can: all},
		"a client's chat":        {Kind: "agent", ID: "builtin", Task: "task_A", Client: "tok_1", Can: all},
	} {
		for _, tl := range box.List(c) {
			if slices.Contains(names, tl.Name) {
				t.Errorf("%s is offered %s", who, tl.Name)
			}
		}
		for _, n := range names {
			if _, err := box.Call(t.Context(), c, n, json.RawMessage(`{"sql":"SELECT 1","data":1}`)); err == nil {
				t.Errorf("%s used %s", who, n)
			}
		}
	}
	call := func(id, name, args string) string {
		t.Helper()
		res, err := box.Call(t.Context(), ofTask(id), name, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Text
	}
	call("task_A", "task_snapshot_save", `{"data":{"price":4,"note":"hunter2"}}`)
	if got := call("task_A", "task_snapshots", `{}`); !strings.Contains(got, `"price":4`) || strings.Contains(got, "hunter2") {
		t.Error(got)
	}
	if got := call("task_B", "task_snapshots", `{"limit":5}`); got != "[]" {
		t.Errorf("another task's snapshots: %s", got)
	}
	call("task_A", "task_sql", `{"sql":"CREATE TABLE IF NOT EXISTS seen (id TEXT)"}`)
	call("task_A", "task_sql", `{"sql":"INSERT INTO seen VALUES (?)","params":["one"]}`)
	if got := call("task_A", "task_sql", `{"sql":"SELECT id FROM seen"}`); !strings.Contains(got, "one") {
		t.Error(got)
	}
	if _, err := box.Call(t.Context(), ofTask("task_B"), "task_sql", json.RawMessage(`{"sql":"SELECT id FROM seen"}`)); err == nil {
		t.Error("one task reads another's database")
	}
}
