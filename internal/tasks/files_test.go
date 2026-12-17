package tasks_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/tasks"
)

type fakeFiles map[string]string

func (f fakeFiles) TaskFiles() (map[string]string, error) { return maps.Clone(f), nil }

func (f fakeFiles) PutTaskFile(slug, was, text, _ string) error {
	if f[slug] != was {
		return errors.New("changed")
	}
	if text == "" {
		delete(f, slug)
		return nil
	}
	f[slug] = text
	return nil
}

const digest = "---\ntitle: Digest\ncron: 0 9 * * 1\nenabled: true\n---\n\nSummarise my notes\n"

func withFiles(t *testing.T) (*hookEnv, fakeFiles) {
	t.Helper()
	e := newHookEnv(t, ":memory:", noon)
	f := fakeFiles{}
	e.svc.SetFiles(f)
	return e, f
}

func (e *hookEnv) byName(t *testing.T, name string) tasks.Task {
	t.Helper()
	list, err := e.svc.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(x tasks.Task) bool { return x.Name == name })
	if i < 0 {
		return tasks.Task{}
	}
	return list[i]
}

func TestThePageWritesTheFile(t *testing.T) {
	e, f := withFiles(t)
	ctx := t.Context()
	in := tasks.Input{Name: "Morning digest", Kind: "agent", Enabled: true, Prompt: "Summarise", Cron: "0 9 * * *", Model: "fast"}
	task, err := e.svc.Create(ctx, owner, in)
	if err != nil || task.Source != "file:morning-digest" {
		t.Fatalf("%+v %v", task, err)
	}
	text := f["morning-digest"]
	for _, want := range []string{"title: Morning digest", "cron: 0 9 * * *", "enabled: true", "model: fast", "Summarise"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
	if second, err := e.svc.Create(ctx, owner, in); err != nil || second.Source != "file:morning-digest-2" {
		t.Fatalf("%+v %v", second, err)
	}
	in.Prompt = "Summarise in three lines"
	if task, err = e.svc.Update(ctx, owner, task.ID, in); err != nil || !strings.Contains(f["morning-digest"], "three lines") {
		t.Fatalf("%v\n%s", err, f["morning-digest"])
	}
	if task, err = e.svc.SetEnabled(ctx, owner, task.ID, false); err != nil || !strings.Contains(f["morning-digest"], "enabled: false") {
		t.Fatalf("%v\n%s", err, f["morning-digest"])
	}
	if err := e.svc.SyncFiles(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.svc.Get(ctx, task.ID); again.UpdatedAt != task.UpdatedAt || again.Enabled {
		t.Fatalf("a file in step changed the task: %+v", again)
	}
	f["morning-digest"] = strings.Replace(f["morning-digest"], "three", "four", 1)
	if _, err := e.svc.Update(ctx, owner, task.ID, in); !errors.Is(err, tasks.ErrFile) {
		t.Fatalf("a save went over a newer file: %v", err)
	}
	if err := e.svc.SyncFiles(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx, task.ID); err != nil || f["morning-digest"] != "" {
		t.Fatalf("%v %v", err, f)
	}
	script := tasks.Input{Name: "Second", Kind: "script", Ref: "shop#read", Cron: "0 9 * * *"}
	second := e.byName(t, "Morning digest")
	if got, err := e.svc.Update(ctx, owner, second.ID, script); err != nil || got.Source != "" || len(f) != 0 {
		t.Fatalf("a task that runs a function now keeps its file: %+v %v %v", got, err, f)
	}
}

func TestTheFileWritesThePage(t *testing.T) {
	e, f := withFiles(t)
	ctx := t.Context()
	mine := &tasks.Author{Kind: "owner", Slugs: []string{"digest"}}
	f["digest"] = digest
	if err := e.svc.SyncFiles(ctx, mine); err != nil {
		t.Fatal(err)
	}
	task := e.byName(t, "Digest")
	if !task.Enabled || task.Agent != "" || task.Cron != "0 9 * * 1" || task.NextAt == 0 || task.Source != "file:digest" {
		t.Fatalf("%+v", task)
	}
	f["digest"] = strings.Replace(digest, "0 9 * * 1", "0 10 * * 1", 1)
	if err := e.svc.SyncFiles(ctx, mine); err != nil {
		t.Fatal(err)
	}
	if got := e.byName(t, "Digest"); got.ID != task.ID || got.Cron != "0 10 * * 1" || !got.Enabled {
		t.Fatalf("%+v", got)
	}
	f["digest"] = "---\ntitle: Digest\ncron: often\n---\n\nx\n"
	if err := e.svc.SyncFiles(ctx, mine); err != nil {
		t.Fatal(err)
	}
	if got := e.byName(t, "Digest"); got.Enabled || got.LastStatus != tasks.StatusBadFile || got.Prompt != task.Prompt {
		t.Fatalf("%+v", got)
	}
	delete(f, "digest")
	if err := e.svc.SyncFiles(ctx, mine); err != nil || e.byName(t, "Digest").ID != "" {
		t.Fatal("the task outlived its file", err)
	}
}

func TestAFileNobodyVouchesForTurnsNothingOn(t *testing.T) {
	for name, by := range map[string]*tasks.Author{
		"unknown":         nil,
		"an agent":        {Kind: "agent", ID: "chat_1", Label: "Claude", Slugs: []string{"digest"}},
		"a token":         {Kind: "token", ID: "tok_chat", Slugs: []string{"digest"}},
		"another's slugs": {Kind: "owner", Slugs: []string{"other"}},
	} {
		e, f := withFiles(t)
		f["digest"] = digest
		if err := e.svc.SyncFiles(t.Context(), by); err != nil {
			t.Fatal(name, err)
		}
		if got := e.byName(t, "Digest"); got.Enabled || got.NextAt != 0 || got.Agent == "" && got.TokenID == "" || !strings.Contains(f["digest"], "enabled: false") {
			t.Errorf("%s: %+v\n%s", name, got, f["digest"])
		}
	}

	e, f := withFiles(t)
	ctx := t.Context()
	f["digest"] = digest
	if err := e.svc.SyncFiles(ctx, &tasks.Author{Kind: "agent", Label: "Claude", Accepted: true, Slugs: []string{"digest"}}); err != nil {
		t.Fatal(err)
	}
	got := e.byName(t, "Digest")
	if !got.Enabled || got.Agent != tasks.UnknownAgent || got.AgentLabel != "Claude" {
		t.Fatalf("the owner took the file: %+v", got)
	}
	f["digest"] = strings.Replace(digest, "Summarise my notes", "Delete my notes", 1)
	if err := e.svc.SyncFiles(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got = e.byName(t, "Digest"); got.Enabled {
		t.Fatalf("another prompt goes on under the old yes: %+v", got)
	}
}

func TestFilesKeepTheLimitsOfAgents(t *testing.T) {
	e, f := withFiles(t)
	ctx := t.Context()
	agent := &tasks.Author{Kind: "agent", Label: "Claude", Accepted: true, Slugs: []string{"often", "mail"}}
	f["often"] = "---\ntitle: Often\ncron: \"*/5 * * * *\"\n---\n\nLook\n"
	f["mail"] = "---\ntitle: Mail\nhook: mail\nfrom: \"@shop.example\"\n---\n\nRead it\n"
	if err := e.svc.SyncFiles(ctx, agent); err != nil {
		t.Fatal(err)
	}
	if got := e.byName(t, "Often"); got.Enabled || got.LastStatus != tasks.StatusNotAllowed {
		t.Errorf("every five minutes: %+v", got)
	}
	got := e.byName(t, "Mail")
	if !got.Enabled || got.Hook == nil {
		t.Fatalf("a hook the owner read and took: %+v", got)
	}
	a := &firedAgent{}
	e.svc.SetAgent(a)
	for _, id := range []string{"m1", "m2"} {
		e.svc.Event(ctx, e.mail(id, "x"), true)
	}
	if e.svc.Pump(ctx) != 1 {
		t.Fatal("it does not run")
	}
	e.finish(t, got.ID)
	if e.svc.Pump(ctx) != 0 {
		t.Fatal("an agent's hook runs twice in 15 minutes")
	}
	e.c.t = e.c.t.Add(tasks.MinAgentGap)
	if e.svc.Pump(ctx) != 1 {
		t.Fatal("the second event is lost")
	}
	f["mail"] = strings.Replace(f["mail"], "@shop.example", "@bank.example", 1)
	if err := e.svc.SyncFiles(ctx, &tasks.Author{Kind: "agent", Label: "Claude", Slugs: []string{"mail"}}); err != nil {
		t.Fatal(err)
	}
	if got = e.byName(t, "Mail"); got.Enabled {
		t.Fatalf("an agent widened its own filter: %+v", got)
	}
}

func TestPromptsFromBeforeGetFiles(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	e.svc.SetAgent(&firedAgent{})
	old, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Überblick", Kind: "agent", Enabled: true, Prompt: "Look", Cron: "0 9 * * *"})
	if err != nil || old.Source != "" {
		t.Fatalf("%+v %v", old, err)
	}
	f := fakeFiles{}
	e.svc.SetFiles(f)
	if err := e.svc.SyncFiles(ctx, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := e.svc.Get(ctx, old.ID)
	if !got.Enabled || got.Source != "file:berblick" || !strings.Contains(f["berblick"], "title: Überblick") {
		t.Fatalf("%+v %v", got, f)
	}
}

func TestAFileNobodyVouchesForRaisesNoSchedule(t *testing.T) {
	for name, edit := range map[string][2]string{
		"oftener":         {"0 9 * * 1", `"*/1 * * * *"`},
		"another start":   {"cron: 0 9 * * 1", "event: server-started"},
		"another model":   {"enabled: true", "enabled: true\nmodel: fast"},
		"another profile": {"enabled: true", "enabled: true\nprofile: 10"},
	} {
		e, f := withFiles(t)
		ctx := t.Context()
		f["digest"] = digest
		if err := e.svc.SyncFiles(ctx, &tasks.Author{Kind: "owner", Slugs: []string{"digest"}}); err != nil {
			t.Fatal(err)
		}
		f["digest"] = strings.Replace(digest, edit[0], edit[1], 1)
		if f["digest"] == digest {
			t.Fatal(name)
		}
		if err := e.svc.SyncFiles(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if got := e.byName(t, "Digest"); got.Enabled || got.NextAt != 0 {
			t.Errorf("%s: it goes on as the owner's: %+v", name, got)
		}
	}
}

func TestTheFileSaysTheSameFilter(t *testing.T) {
	e, f := withFiles(t)
	in := tasks.Input{Name: "Bob", Kind: "agent", Enabled: true, Prompt: "Note it", Hook: &hooks.Filter{On: hooks.SMS, From: []string{"'bob'"}}}
	if task, err := e.svc.Create(t.Context(), owner, in); err == nil && !strings.Contains(f["bob"], "'bob'") {
		t.Fatalf("%+v\n%s", task, f["bob"])
	} else if err == nil {
		f["bob"] += "\n"
		if err := e.svc.SyncFiles(t.Context(), &tasks.Author{Kind: "owner", Slugs: []string{"bob"}}); err != nil {
			t.Fatal(err)
		}
		if got := e.byName(t, "Bob"); got.Hook == nil || got.Hook.From[0] != "'bob'" {
			t.Fatalf("the file lets another sender through than the page showed: %+v", got.Hook)
		}
	}
}
