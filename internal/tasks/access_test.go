package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/workspace"
)

type fakeAccess struct {
	tokens  map[string][]string
	paused  bool
	missing bool
	leases  *workspace.Leases
}

func (f fakeAccess) EditedBy(slug string) (workspace.Lease, bool) {
	if f.leases == nil {
		return workspace.Lease{}, false
	}
	return f.leases.Of(slug)
}

func (f fakeAccess) Ready(_ context.Context, _ skills.Caller, _ string) error {
	if f.paused {
		return &skills.AppMissingError{Paused: true, Message: "paused"}
	}
	if f.missing {
		return &skills.AppMissingError{Message: "com.example is not installed on the phone"}
	}
	return nil
}

func (f fakeAccess) TokenPrincipal(_ context.Context, id string) (auth.Principal, error) {
	sc, ok := f.tokens[id]
	if !ok {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: "token", TokenID: id, Scopes: sc}, nil
}

func (f fakeAccess) Authorize(_ context.Context, c skills.Caller, _, name string) (skills.Grant, error) {
	if f.paused {
		return skills.Grant{}, &skills.AppMissingError{Paused: true, Message: "paused"}
	}
	if c.Allow != nil && !c.Allow(name) {
		return skills.Grant{}, skills.ErrDenied
	}
	return skills.Grant{}, nil
}

func accessSetup(t *testing.T) (*tasks.Service, *fakeRuns, fakeAccess) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := fakeAccess{tokens: map[string][]string{"tok_mail": {"mail.read"}, "tok_both": {"mail.read", "numbers.read"}, "tok_chat": {"agent.chat"}, "tok_none": {}}}
	fr := &fakeRuns{}
	return tasks.New(st.Q, fr, tasks.Access{Skills: f, Tokens: f}, time.Now, time.UTC), fr, f
}

func token(id string) auth.Principal { return auth.Principal{Kind: "token", TokenID: id} }

func TestTaskAccess(t *testing.T) {
	mailTask := tasks.Input{Name: "Mail", Kind: "script", Enabled: true, Ref: "demo#mail", Event: "apk-installed"}
	agentTask := tasks.Input{Name: "Ask", Kind: "agent", Enabled: true, Prompt: "Summarise", Event: "apk-installed"}
	cases := []struct {
		name string
		by   auth.Principal
		in   tasks.Input
		want error
	}{
		{"owner script", owner, mailTask, nil},
		{"owner agent", owner, agentTask, nil},
		{"token with the scope", token("tok_mail"), mailTask, nil},
		{"token without the scope", token("tok_none"), mailTask, skills.ErrDenied},
		{"token that may chat", token("tok_chat"), agentTask, nil},
		{"token that may not chat", token("tok_mail"), agentTask, tasks.ErrDenied},
		{"stale scopes in the request", auth.Principal{Kind: "token", TokenID: "tok_none", Scopes: []string{"*"}}, mailTask, skills.ErrDenied},
		{"revoked token", token("tok_gone"), mailTask, tasks.ErrNoToken},
		{"no principal", auth.Principal{}, mailTask, tasks.ErrDenied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _, _ := accessSetup(t)
			ctx := t.Context()
			svc.SetAgent(&fakeAgent{})
			made, err := svc.Create(ctx, c.by, c.in)
			if !errors.Is(err, c.want) || (c.want == nil && made.TokenID != c.by.TokenID) {
				t.Fatalf("create: %v %+v", err, made)
			}
			mine, err := svc.Create(ctx, owner, c.in)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.SetEnabled(ctx, c.by, mine.ID, true); !errors.Is(err, c.want) {
				t.Errorf("enable: %v", err)
			}
			if _, err := svc.RunNow(ctx, c.by, mine.ID); !errors.Is(err, c.want) {
				t.Errorf("run: %v", err)
			}
			got, err := svc.Update(ctx, c.by, mine.ID, c.in)
			if !errors.Is(err, c.want) {
				t.Errorf("update: %v", err)
			}
			if c.want == nil && got.TokenID != c.by.TokenID {
				t.Errorf("the saved task belongs to %q", got.TokenID)
			}
			if got, _ := svc.Get(ctx, mine.ID); c.want != nil && got.TokenID != "" {
				t.Errorf("a refused edit changed the task: %+v", got)
			}
		})
	}
}

func TestTaskCallers(t *testing.T) {
	svc, fr, f := accessSetup(t)
	ctx := t.Context()
	in := tasks.Input{Name: "Mail", Kind: "script", Enabled: true, Ref: "demo#mail", Event: "apk-installed"}
	mine, _ := svc.Create(ctx, owner, in)
	theirs, err := svc.Create(ctx, token("tok_mail"), in)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name         string
		by           auth.Principal
		task, caller string
		allow        []string
	}{
		{"owner runs the owner's", owner, mine.ID, mine.ID, []string{"mail", "sms", "net"}},
		{"owner runs a token's", owner, theirs.ID, "tok_mail", []string{"mail"}},
		{"token runs the owner's", token("tok_both"), mine.ID, "tok_both", []string{"mail", "sms"}},
		{"token runs another token's", token("tok_both"), theirs.ID, "tok_both", []string{"mail"}},
	} {
		fr.got = nil
		if _, err := svc.RunNow(ctx, c.by, c.task); err != nil || len(fr.got) != 1 {
			t.Fatal(c.name, err)
		}
		got := fr.got[0].Caller
		if got.Kind != "task" || got.ID != c.caller {
			t.Errorf("%s: %s %s", c.name, got.Kind, got.ID)
		}
		for _, need := range []string{"mail", "sms", "net"} {
			if ok := got.Allow == nil || got.Allow(need); ok != slices.Contains(c.allow, need) {
				t.Errorf("%s: %s allowed %v", c.name, need, ok)
			}
		}
	}

	if _, err := svc.RunNow(ctx, owner, theirs.ID); err != nil {
		t.Fatal(err)
	}
	queued := fr.got[len(fr.got)-1].Caller
	delete(f.tokens, "tok_mail")
	if queued.Allow("mail") {
		t.Error("a queued run kept the rights of a revoked token")
	}
	fr.got = nil
	if n := svc.Fire(ctx, "apk-installed"); n != 1 || len(fr.got) != 1 || fr.got[0].TaskID != mine.ID {
		t.Errorf("fired %d: %+v", n, fr.got)
	}
	if got, _ := svc.Get(ctx, theirs.ID); got.LastStatus != "failed" {
		t.Errorf("a refused trigger was recorded as %q", got.LastStatus)
	}
	if _, err := svc.RunNow(ctx, owner, theirs.ID); !errors.Is(err, tasks.ErrNoToken) {
		t.Error(err)
	}
	if got, err := svc.SetEnabled(ctx, token("tok_none"), theirs.ID, false); err != nil || got.Enabled {
		t.Error("a token could not turn a task off", err)
	}
}

func TestTaskAccessClosedWithoutWiring(t *testing.T) {
	svc, _, _ := setup(t)
	in := tasks.Input{Name: "Mail", Kind: "script", Ref: "demo#mail", Event: "apk-installed"}
	if _, err := svc.Create(t.Context(), token("tok_1"), in); !errors.Is(err, tasks.ErrDenied) {
		t.Fatal(err)
	}
}

func TestTasksAnAgentMade(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()
	scopes := []string{"mail.read", "tasks.write"}
	on := true
	fr := &fakeRuns{}
	svc := tasks.New(st.Q, fr, tasks.Access{Skills: fakeAccess{}, Agent: func(context.Context) []string {
		if !on {
			return nil
		}
		return scopes
	}}, time.Now, time.UTC)
	ag := &fakeAgent{}
	svc.SetAgent(ag)
	me := tasks.Maker{Key: "agent:builtin", Label: "Claude Code", Connection: "conn_1"}
	daily := tasks.Input{Name: "Mail", Kind: "script", Enabled: true, Ref: "demo#mail", Cron: "0 8 * * *"}
	made, err := svc.AgentCreate(ctx, me, daily)
	if err != nil || made.Agent != "agent:builtin" || made.AgentLabel != "Claude Code" || made.Connection != "conn_1" || made.TokenID != "" {
		t.Fatalf("%v %+v", err, made)
	}
	for _, c := range []struct {
		name string
		in   tasks.Input
		want error
	}{
		{"a need it lacks", tasks.Input{Name: "SMS", Kind: "script", Ref: "demo#sms", Cron: "@daily"}, tasks.ErrAgentDenied},
		{"every 5 minutes", tasks.Input{Name: "Often", Kind: "script", Ref: "demo#mail", Cron: "*/5 * * * *"}, tasks.ErrTooOften},
		{"two minutes apart", tasks.Input{Name: "Pair", Kind: "script", Ref: "demo#mail", Cron: "0,2 9 * * *"}, tasks.ErrTooOften},
		{"across the hour", tasks.Input{Name: "Edge", Kind: "script", Ref: "demo#mail", Cron: "0,50 9-10 * * *"}, tasks.ErrTooOften},
		{"every 15 minutes", tasks.Input{Name: "Quarter", Kind: "script", Ref: "demo#mail", Cron: "*/15 * * * *"}, nil},
		{"a prompt", tasks.Input{Name: "Ask", Kind: "agent", Enabled: true, Prompt: "Check the offers", Event: "server-started"}, nil},
	} {
		if _, err := svc.AgentCreate(ctx, me, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	fr.got = nil
	if _, err := svc.RunNow(ctx, owner, made.ID); err != nil || len(fr.got) != 1 {
		t.Fatal(err)
	}
	got := fr.got[0].Caller
	if got.Kind != "task" || got.ID != made.ID || !got.Allow("mail") || got.Allow("sms") || !got.Allow("image") {
		t.Errorf("the run is not limited to the agent's scopes: %+v", got)
	}
	scopes = []string{"tasks.write"}
	if got.Allow("mail") {
		t.Error("a queued run kept a scope the agent lost")
	}
	if n := svc.Fire(ctx, "server-started"); n != 1 || !ag.owner {
		t.Errorf("a run no token started was marked as a token's: %d %v", n, ag.owner)
	}
	on = false
	if _, err := svc.RunNow(ctx, owner, made.ID); !errors.Is(err, tasks.ErrAgentDenied) {
		t.Errorf("a task ran while its agent was off: %v", err)
	}
	on = true
	scopes = []string{"mail.read"}

	other := tasks.Maker{Key: "agent:other"}
	if _, err := svc.AgentUpdate(ctx, other, made.ID, daily); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("another agent changed the task: %v", err)
	}
	if _, err := svc.AgentGet(ctx, other, made.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Error(err)
	}
	renamed := daily
	renamed.Name, renamed.Cron = "Morning mail", "*/5 * * * *"
	kept, err := svc.Update(ctx, owner, made.ID, renamed)
	if err != nil || kept.Agent != "agent:builtin" || kept.AgentLabel != "Claude Code" || kept.Connection != "conn_1" || kept.Name != "Morning mail" {
		t.Fatalf("renaming or moving the time adopted the agent's task: %v %+v", err, kept)
	}
	changed := daily
	changed.Params = json.RawMessage(`{"folder":"all"}`)
	mine, err := svc.Update(ctx, owner, made.ID, changed)
	if err != nil || mine.Agent != "" || mine.AgentLabel != "" || mine.Connection != "" {
		t.Fatalf("the owner's save did not make the task the owner's: %v %+v", err, mine)
	}
	if _, err := svc.AgentGet(ctx, me, made.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Error("the agent still owns a task the owner saved")
	}

	for i := range tasks.MaxAgentTasks {
		if _, err := svc.AgentCreate(ctx, other, tasks.Input{Name: "N", Kind: "agent", Prompt: "x", Event: "apk-installed"}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := svc.AgentCreate(ctx, other, tasks.Input{Name: "N", Kind: "agent", Prompt: "x", Event: "apk-installed"}); !errors.Is(err, tasks.ErrTooMany) {
		t.Errorf("more than %d schedules: %v", tasks.MaxAgentTasks, err)
	}
	if _, err := svc.AgentCreate(ctx, me, tasks.Input{Name: "N", Kind: "agent", Prompt: "x", Event: "apk-installed"}); err != nil {
		t.Errorf("the cap is per agent: %v", err)
	}
	if _, err := svc.AgentCreate(ctx, tasks.Maker{}, daily); !errors.Is(err, tasks.ErrAgentDenied) {
		t.Error(err)
	}
}

func TestCronGap(t *testing.T) {
	for expr, want := range map[string]time.Duration{
		"0 8 * * *":       time.Hour,
		"*/15 * * * *":    15 * time.Minute,
		"*/5 * * * *":     5 * time.Minute,
		"0,50 9 * * *":    50 * time.Minute,
		"0,50 9,10 * * *": 10 * time.Minute,
		"0,50 0,23 * * *": 10 * time.Minute,
		"@hourly":         time.Hour,
	} {
		c, err := tasks.ParseCron(expr)
		if err != nil || c.Gap() != want {
			t.Errorf("%s: %v %v", expr, c.Gap(), err)
		}
	}
}

func TestTaskSkipsWhenTheAppIsMissing(t *testing.T) {
	cases := []struct {
		name    string
		access  fakeAccess
		status  string
		submits int
	}{
		{"installed", fakeAccess{}, tasks.StatusStarted, 1},
		{"missing on the phone", fakeAccess{missing: true}, tasks.StatusAppMissing, 0},
		{"paused", fakeAccess{paused: true}, tasks.StatusPaused, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, err := store.Open(t.Context(), ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			fr := &fakeRuns{}
			refused := 0
			svc := tasks.New(st.Q, fr, tasks.Access{Skills: c.access, Tokens: c.access}, time.Now, time.UTC)
			svc.OnRefused(func(tasks.Task, string) { refused++ })
			task, err := svc.Create(t.Context(), owner, tasks.Input{Name: "Sync", Kind: "script", Enabled: true, Ref: "com-example#sync", Event: "apk-installed"})
			if err != nil {
				t.Fatal(err)
			}
			svc.Fire(t.Context(), "apk-installed")
			got, _ := svc.Get(t.Context(), task.ID)
			if got.LastStatus != c.status || len(fr.got) != c.submits || refused != 0 || !got.Enabled {
				t.Fatalf("status %q, %d runs, %d refusals, enabled %v", got.LastStatus, len(fr.got), refused, got.Enabled)
			}
		})
	}
}

// TestTaskSkipsWhileTheSkillIsEdited covers schedules and events: no run, no failure, nothing to repair.
func TestTaskSkipsWhileTheSkillIsEdited(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	access := fakeAccess{leases: workspace.NewLeases(clock)}
	fr := &fakeRuns{}
	refused := 0
	svc := tasks.New(st.Q, fr, tasks.Access{Skills: access, Tokens: access}, clock, time.UTC)
	svc.OnRefused(func(tasks.Task, string) { refused++ })
	create := func(in tasks.Input) string {
		in.Kind, in.Enabled = "script", true
		task, err := svc.Create(t.Context(), owner, in)
		if err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	hook := create(tasks.Input{Name: "Hook", Ref: "com.example#sync", Event: "apk-installed"})
	cron := create(tasks.Input{Name: "Cron", Ref: "com-example#sync", Cron: "*/5 * * * *"})
	create(tasks.Input{Name: "Other", Ref: "other#sync", Event: "apk-installed"})
	if got, _ := svc.Get(t.Context(), hook); got.Ref != "com-example#sync" {
		t.Fatal("a package names the skill of its app", got.Ref)
	}
	if err := access.leases.Take("com-example", workspace.Editor{Actor: "agent-builtin"}, false); err != nil {
		t.Fatal(err)
	}
	svc.Fire(t.Context(), "apk-installed")
	now = now.Add(5 * time.Minute)
	svc.Tick(t.Context())
	for _, id := range []string{hook, cron} {
		if got, _ := svc.Get(t.Context(), id); got.LastStatus != tasks.StatusEditing || got.LastRunID != "" || got.LastAt == 0 {
			t.Fatalf("%+v", got)
		}
	}
	if len(fr.got) != 1 || fr.got[0].Ref != "other#sync" || refused != 0 {
		t.Fatalf("%+v, %d refusals", fr.got, refused)
	}
	if _, err := svc.RunNow(t.Context(), owner, hook); err != nil || len(fr.got) != 2 {
		t.Fatal("the owner's own run goes on from main", fr.got, err)
	}
	now = now.Add(workspace.LeaseIdle)
	svc.Tick(t.Context())
	if len(fr.got) != 3 {
		t.Fatal("the schedule goes on when the editing ends", fr.got)
	}
}

type liteAccess struct{ fakeAccess }

func (f liteAccess) TokenPrincipal(ctx context.Context, id string) (auth.Principal, error) {
	p, err := f.fakeAccess.TokenPrincipal(ctx, id)
	p.Mode = auth.ModeLite
	return p, err
}

func TestALiteTokenSchedulesNoPrompt(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := liteAccess{fakeAccess{tokens: map[string][]string{"tok_chat": {"agent.chat", "tasks.write"}}}}
	s := tasks.New(st.Q, &fakeRuns{}, tasks.Access{Skills: f, Tokens: f}, time.Now, time.UTC)
	_, err = s.Create(t.Context(), token("tok_chat"), tasks.Input{Name: "x", Kind: tasks.KindAgent, Prompt: "Pay", Cron: "0 8 * * *", Enabled: true})
	if !errors.Is(err, tasks.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), token("tok_chat"), tasks.Input{Name: "x", Kind: tasks.KindScript, Ref: "a#f", Cron: "0 8 * * *", Enabled: true}); errors.Is(err, tasks.ErrNoToken) {
		t.Fatal(err)
	}
}
