package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tasks"
)

func (e *signInEnv) openAsk(run string) inbox.InboxItem {
	e.t.Helper()
	l := e.a.Surfaces.Asks.OfRun(e.t.Context(), run)
	if len(l) != 1 || l[0].Status != asks.StatusPending {
		e.t.Fatalf("%+v", l)
	}
	it, err := e.a.Surfaces.Inbox.Get(e.t.Context(), l[0].Item)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func (e *signInEnv) late(it inbox.InboxItem, why string) {
	e.t.Helper()
	d := inbox.AllowOnce
	if it.Kind == inbox.KindSignIn {
		d = inbox.Deny
	}
	status, b := e.send(e.owner, http.MethodPost, "/api/v1/inbox/"+it.ID+"/decision", `{"nonce":"`+it.Nonce+`","decision":"`+string(d)+`"}`)
	if status != http.StatusConflict || !strings.Contains(b, "no-effect") {
		e.t.Errorf("a late answer gave %d %s", status, b)
	}
	got, err := e.a.Surfaces.Inbox.Get(e.t.Context(), it.ID)
	if err != nil || got.Result == nil || got.Result.State != inbox.ResultNothing || !strings.Contains(got.Result.Reason, why) {
		e.t.Errorf("the request does not say %q: %+v %v", why, got.Result, err)
	}
}

func TestARunThatEndedTakesItsQuestionBack(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		why string
		end func(e *signInEnv, run string)
	}{
		"stopped": {"was stopped", func(e *signInEnv, run string) {
			if _, err := e.a.Agents.Runs.Cancel(e.t.Context(), run); err != nil {
				e.t.Fatal(err)
			}
		}},
		"failed": {"failed", func(e *signInEnv, run string) {
			if _, err := e.a.Agents.Runs.Settle(e.t.Context(), run, runs.StatusFailed, "x", ""); err != nil {
				e.t.Fatal(err)
			}
		}},
		"service deleted": {"service was turned off or deleted", func(e *signInEnv, _ string) {
			if status, b := e.send(e.owner, http.MethodDelete, "/api/v1/mcp-services/shop", ""); status >= 300 {
				e.t.Fatal(status, b)
			}
		}},
		"service turned off": {"service was turned off", func(e *signInEnv, _ string) {
			if status, b := e.send(e.owner, http.MethodPut, "/api/v1/mcp-services/shop", `{"title":"Shop","enabled":false,"tools":[]}`); status != http.StatusOK {
				e.t.Fatal(status, b)
			}
		}},
		"key removed": {"key that started it was removed", func(e *signInEnv, _ string) {
			l, err := e.a.Agents.Services.List(e.t.Context())
			if err != nil || len(l) != 1 || len(l[0].Keys) != 1 {
				e.t.Fatal(l, err)
			}
			if status, b := e.send(e.owner, http.MethodDelete, "/api/v1/mcp-services/shop/keys/"+l[0].Keys[0].ID, ""); status >= 300 {
				e.t.Fatal(status, b)
			}
		}},
		"skill deleted": {"skill was deleted", func(e *signInEnv, _ string) {
			if err := e.a.Agents.Skills.Delete(e.t.Context(), "com-example-shop", "Owner"); err != nil {
				e.t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSignInEnv(t)
			e.payingSkill()
			e.set("agents.spend", "limit")
			s := e.program("shop", e.service("shop", shopService))
			_, out := e.call(s, "pay", map[string]any{"amount": 12})
			run, _ := out["run"].(string)
			it := e.openAsk(run)
			tc.end(e, run)
			e.until("the question closes", func() bool {
				got, _ := e.a.Surfaces.Inbox.Get(t.Context(), it.ID)
				return got.Status == inbox.StatusExpired
			})
			e.late(it, tc.why)
			r, err := e.a.Agents.Runs.Get(t.Context(), run)
			if err != nil || r.Status != runs.StatusCancelled && r.Status != runs.StatusFailed || e.taps() != 0 {
				t.Errorf("%+v %v, %d taps", r, err, e.taps())
			}
		})
	}
}

func TestARevokedTokenTakesItsQuestionsAndSignInsBack(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.payingSkill()
	id, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	_, ran := e.call(e.mcp(token), "skills_call", map[string]any{"ref": "com-example-shop#pay", "params": map[string]any{"amount": 3, "size": "L"}})
	it := e.openAsk(ran["run"].(string))
	own, err := e.a.Surfaces.SignIn.Request(ctx, signin.Caller{Key: "token:" + id, Reader: "agents"}, signin.Request{App: shopApp, Fields: []string{"password"}, Reason: "To read"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Auth.RevokeAPIToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.late(it, "revoked")
	e.late(e.item(own), "no access")
}

func (e *signInEnv) item(tk signin.Ticket) inbox.InboxItem {
	e.t.Helper()
	it, err := e.a.Surfaces.Inbox.Get(e.t.Context(), tk.Item())
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func TestAStoppedRunTakesItsSignInBack(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.waitingSkill()
	_, token, _ := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	_, ran := e.call(e.mcp(token), "skills_call", map[string]any{"ref": "com-example-shop#pay"})
	run := ran["run"].(string)
	l := e.a.Surfaces.SignIn.OfRun(ctx, run)
	if len(l) != 1 {
		t.Fatal(l)
	}
	it := e.item(l[0])
	nonce, _ := e.a.Surfaces.SignIn.Private(ctx, l[0])
	if _, err := e.a.Agents.Runs.Cancel(ctx, run); err != nil {
		t.Fatal(err)
	}
	status, b := e.send(e.owner, http.MethodPost, "/api/v1/signin/"+l[0].ID+"/answer", `{"nonce":"`+nonce+`","values":{"password":"`+typedOne+`"}}`)
	if status != http.StatusConflict || !strings.Contains(b, "no-effect") || !strings.Contains(b, "was stopped") {
		t.Errorf("a late sign-in gave %d %s", status, b)
	}
	e.late(it, "was stopped")
}

func (e *signInEnv) waitingChat(taskID string) (string, inbox.InboxItem) {
	e.t.Helper()
	ctx := e.t.Context()
	c, err := e.a.Agents.Agent.Create(ctx, "Shop", agent.SourceTask, taskID)
	if err != nil {
		e.t.Fatal(err)
	}
	a, err := e.a.Surfaces.Asks.Request(ctx, asks.Caller{Key: "agent:builtin", Label: "Agent", Chat: c.ID, Unattended: true}, asks.Request{Kind: asks.KindQuestion, Title: "Which size?", Options: []string{"M", "L"}})
	if err != nil {
		e.t.Fatal(err)
	}
	it, err := e.a.Surfaces.Inbox.Get(ctx, a.Item)
	if err != nil {
		e.t.Fatal(err)
	}
	return c.ID, it
}

func TestAChatThatEndedTakesItsQuestionBack(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		why string
		end func(e *signInEnv, chat string)
	}{
		"stopped": {"was stopped", func(e *signInEnv, chat string) {
			if status, b := e.send(e.owner, http.MethodPost, "/api/v1/agent/chats/"+chat+"/cancel", ""); status != http.StatusOK {
				e.t.Fatal(status, b)
			}
		}},
		"deleted": {"was deleted", func(e *signInEnv, chat string) {
			if err := e.a.Agents.Agent.Delete(e.t.Context(), chat); err != nil {
				e.t.Fatal(err)
			}
		}},
		"failed": {"failed", func(e *signInEnv, chat string) {
			if err := e.a.Store.Q.SetAgentChatStatus(e.t.Context(), db.SetAgentChatStatusParams{ID: chat, Status: agent.StatusFailed, Error: "x"}); err != nil {
				e.t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSignInEnv(t)
			chat, it := e.waitingChat("")
			tc.end(e, chat)
			err := e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, "M")
			got, _ := e.a.Surfaces.Inbox.Get(t.Context(), it.ID)
			if !errors.Is(err, inbox.ErrNoEffect) || got.Result == nil || !strings.Contains(got.Result.Reason, tc.why) {
				t.Errorf("%v %+v", err, got.Result)
			}
		})
	}
}

func TestADeletedTaskTakesTheQuestionOfItsChatBack(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	task, err := e.a.Agents.Tasks.Create(ctx, auth.Principal{Kind: "owner"}, tasks.Input{Name: "Shop", Kind: tasks.KindAgent, Enabled: true, Cron: "0 9 * * *", Prompt: "Buy"})
	if err != nil {
		t.Fatal(err)
	}
	_, it := e.waitingChat(task.ID)
	if err := e.a.Agents.Tasks.Delete(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.a.Surfaces.Inbox.Get(ctx, it.ID); got.Status != inbox.StatusExpired || got.Result == nil || !strings.Contains(got.Result.Reason, "task") {
		t.Fatalf("%s %+v", got.Status, got.Result)
	}
}

func TestAnIdleChatKeepsItsQuestion(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, it := e.waitingChat("")
	e.a.endAsks(t.Context())
	if got, _ := e.a.Surfaces.Inbox.Get(t.Context(), it.ID); got.Status != inbox.StatusPending {
		t.Fatalf("%s %+v", got.Status, got.Result)
	}
	if err := e.a.Surfaces.Inbox.Answer(t.Context(), it.ID, it.Nonce, "M"); err != nil {
		t.Fatal(err)
	}
}

func TestAStepNobodyWaitsForSaysSo(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	id, _, err := agentApprovals{in: e.a.Surfaces.Inbox, asks: e.a.Surfaces.Asks, works: e.a.Works}.Request(context.WithoutCancel(ctx), agent.Approval{Ref: "call_1", Sender: "Agent", Title: "Agent wants to use sms_send", Details: "{}", GrantKey: "agent:sms_send", Tool: "sms_send"})
	if err != nil {
		t.Fatal(err)
	}
	it, err := e.a.Surfaces.Inbox.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	e.late(it, "no longer waits")
}

func TestADraftOfADeletedChatTakesItsQuestionBack(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	chat, _ := e.waitingChat("")
	a, err := e.a.Surfaces.Asks.Request(ctx, asks.Caller{Key: "skill:shop", Label: "Skill shop", Run: draftRun + "shop", After: draftRun + "shop", Chat: chat}, asks.Request{Kind: asks.KindQuestion, Title: "Which colour?", Options: []string{"Red", "Blue"}})
	if err != nil {
		t.Fatal(err)
	}
	e.a.endAsks(ctx)
	if got, _ := e.a.Surfaces.Inbox.Get(ctx, a.Item); got.Status != inbox.StatusPending {
		t.Fatalf("%s %+v", got.Status, got.Result)
	}
	if err := e.a.Agents.Agent.Delete(ctx, chat); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.a.Surfaces.Inbox.Get(ctx, a.Item); got.Status != inbox.StatusExpired || got.Result == nil || !strings.Contains(got.Result.Reason, "was deleted") {
		t.Fatalf("%s %+v", got.Status, got.Result)
	}
}
