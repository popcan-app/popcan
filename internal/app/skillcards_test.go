package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestSkillCards(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := func() time.Time { return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC) }
	in := inbox.New(st.Q, now, nil)
	log := audit.New(st.Q, now, nil)
	sk := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{}, now)
	sk.SetNotices(skillNotices{in: in, audit: log})
	in.OnResolved(skillsAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error { return resolveSkillCard(ctx, sk, r) }))

	src := "import { fn } from \"popcan\"\nexport const meta = { name: \"Hi\" }\nexport const hi = fn({ why: \"Hi\" }, () => 1)\n"
	if _, err := sk.Save(ctx, "hi", scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, _ := sk.Review(ctx, "hi")
	start, err := sk.Approve(ctx, "hi", []string{"hi"}, rv.Shown)
	if err != nil {
		t.Fatal(err)
	}
	agent := skills.Caller{Kind: "agent", ID: "builtin"}
	body := strings.Replace(src, "() => 1", "() => 2", 1)
	if _, _, err := sk.SaveDraft(ctx, agent, "Built-in agent", "hi", []skills.FileChange{{Path: "index.ts", Content: &body}}, false, "Two"); err != nil {
		t.Fatal(err)
	}
	inChat := chatref.With(ctx, chatref.Ref{Chat: "chat_1", Agent: "Claude Code"})
	if res, err := sk.ApplyDraft(inChat, agent, "Built-in agent", "hi", "returns two"); err != nil || !res.Applied {
		t.Fatal(res, err)
	}
	items, _, _ := in.List(ctx, inbox.FilterAll, "", 10)
	if len(items) != 1 || items[0].Kind != inbox.KindQuestion || !strings.Contains(items[0].Details, "+export const hi = fn({ why: \"Hi\" }, () => 2)") || items[0].Options[1] != answerRevert {
		t.Fatalf("%+v", items)
	}
	if it := items[0]; it.Chat != "chat_1" || it.Skill != "hi" || it.Sender != "Claude Code" || it.Title != "Claude Code changed the skill hi" {
		t.Fatalf("the card names the chat's agent and links the chat and skill: %+v", it)
	}
	if rows, _ := log.List(ctx, 0, 10); len(rows) != 1 || rows[0].Action != "skills-self-apply" || rows[0].Actor != "agent:agent-builtin" {
		t.Fatalf("audit %+v", rows)
	}
	if err := in.Answer(ctx, items[0].ID, items[0].Nonce, answerRevert); err != nil {
		t.Fatal(err)
	}
	after, _ := sk.Get(ctx, "hi")
	if after.TreeHash != start.TreeHash || after.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("one click reverts to the approved version: %+v", after)
	}

	svc := asks.New(asks.Deps{Q: st.Q, Inbox: in, Policy: func(context.Context) agentpolicy.Policy {
		return agentpolicy.From(func(k string) string {
			return map[string]string{agentpolicy.KeyWork: "true", agentpolicy.KeySend: agentpolicy.Limit, agentpolicy.KeySpend: agentpolicy.Limit, agentpolicy.KeyPayLimit: "1000", agentpolicy.KeyPayDayLimit: "1000", agentpolicy.KeyPayCurrency: "EUR", agentpolicy.KeyDelete: agentpolicy.Yes}[k]
		})
	}, Now: now, Log: store.NopLogger()})
	q := ownerAsk{asks: svc}
	c := toolbox.Caller{Kind: "token", ID: "tok_1", Label: "MCP client"}
	asked, err := q.Ask(ctx, c, toolbox.Question{Title: "Which account?"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := q.Answer(ctx, c, asked.ID, 0); err != nil || got.Status != inbox.StatusPending {
		t.Fatal(got, err)
	}
	if _, err := q.Answer(ctx, toolbox.Caller{Kind: "token", ID: "tok_2"}, asked.ID, 0); !errors.Is(err, toolbox.ErrQuestion) {
		t.Fatal(err)
	}

	builtin := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent"}
	chatA := chatref.With(ctx, chatref.Ref{Chat: "chat_a", Agent: "Claude Code"})
	chatB := chatref.With(ctx, chatref.Ref{Chat: "chat_b", Agent: "The built-in agent"})
	qa, err := q.Ask(chatA, builtin, toolbox.Question{Title: "Which card?", Options: []string{"Gold", "Silver"}})
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := in.Get(ctx, qa.Item)
	if shown.Chat != "chat_a" || shown.Sender != "Claude Code" || shown.SenderKey != "agent:agent:builtin" {
		t.Fatalf("%+v", shown)
	}
	for _, tc := range []struct {
		name string
		ctx  context.Context
		ok   bool
	}{
		{"same chat", chatA, true},
		{"another chat", chatB, false},
		{"no chat", ctx, false},
	} {
		_, err := q.Answer(tc.ctx, builtin, qa.ID, 0)
		if (err == nil) != tc.ok || !tc.ok && !errors.Is(err, toolbox.ErrQuestion) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
}
