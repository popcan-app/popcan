package app

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAYesWhileAgentsAreOffSaysWhyNothingRuns(t *testing.T) {
	t.Parallel()
	for key, why := range map[string]string{agentpolicy.KeyWork: "Agents may not work now, so nothing runs.", "agent.enabled": "The built-in agent is turned off, so nothing runs."} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			e := newSignInEnv(t)
			ctx := t.Context()
			e.set("agent.enabled", "true")
			e.set("agent.consent", "true")
			e.payingSkill()
			r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#pay", Params: mustJSON(map[string]any{"amount": 3, "size": "L"}), Caller: skills.Caller{Kind: "agent", ID: "builtin"}, CallerLabel: "Agent"})
			if err != nil {
				t.Fatal(err)
			}
			e.until("the run waits", func() bool {
				r, _ = e.a.Agents.Runs.Get(ctx, r.ID)
				return r.Status == runs.StatusWaiting
			})
			ofRun := e.openAsk(r.ID)
			_, ofChat := e.waitingChat("")
			e.set(key, "false")

			e.late(ofRun, why)
			if r, _ = e.a.Agents.Runs.Get(ctx, r.ID); r.Status != runs.StatusFailed || !strings.HasSuffix(r.Error, "the built-in agent is turned off") {
				t.Errorf("%+v", r)
			}

			if err := e.a.Surfaces.Inbox.Answer(ctx, ofChat.ID, ofChat.Nonce, "M"); err != nil {
				t.Fatal(err)
			}
			e.until("the question of the chat says why", func() bool {
				it, _ := e.a.Surfaces.Inbox.Get(ctx, ofChat.ID)
				return it.Result != nil && it.Result.State == inbox.ResultNothing && strings.HasPrefix(it.Result.Reason, why)
			})
			e.until("the owner is told", func() bool {
				l, _, _ := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
				for _, it := range l {
					if it.Kind == inbox.KindInfo && strings.Contains(it.Body, why) {
						return true
					}
				}
				return false
			})
		})
	}
}

func TestADeletedMessageStartsNothing(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.set(agentpolicy.KeyRead, agentpolicy.ReadAll)
	if _, err := e.a.Store.Q.TelThreadUpsert(ctx, db.TelThreadUpsertParams{ID: "tt_a", LineID: e.line, Peer: "+15550142", LastDir: "in", LastAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Store.Q.TelMessageInsert(ctx, db.TelMessageInsertParams{ID: "ts_a", ThreadID: "tt_a", Direction: "in", Text: "x", Source: "poll", At: 1, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if !e.a.readable(ctx, hooks.SMS, "ts_a", "") {
		t.Fatal("a stored message cannot be read")
	}
	if err := e.a.Surfaces.Numbers.DeleteThread(ctx, "tt_a"); err != nil {
		t.Fatal(err)
	}
	if e.a.readable(ctx, hooks.SMS, "ts_a", "") || e.a.readable(ctx, hooks.Call, "tc_gone", "") {
		t.Fatal("a task would start on a deleted message")
	}
}
