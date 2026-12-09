package tasks_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
)

type fakeAccess struct {
	tokens map[string][]string
}

func (f fakeAccess) TokenPrincipal(_ context.Context, id string) (auth.Principal, error) {
	sc, ok := f.tokens[id]
	if !ok {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: "token", TokenID: id, Scopes: sc}, nil
}

func (f fakeAccess) Authorize(_ context.Context, c skills.Caller, _, name string) (skills.Grant, error) {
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
