package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const plainSkill = `import { fn } from "popcan"
export const meta = { name: "Plain", needs: [] }
export const say = fn({ why: "Say", needs: [] }, () => "hello")
`

func TestAScheduleKeepsTheMarkOfItsChat(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.set("agent.enabled", "true")
	e.set("agent.consent", "true")
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Popcan Agent", Can: func(string) bool { return true }}
	in := func(outside string) context.Context {
		return chatref.With(t.Context(), chatref.Ref{Chat: "chat_1", Agent: "Popcan Agent", Source: "task", Event: outside, Outside: outside})
	}
	save := func(ctx context.Context, args map[string]any) tasks.Task {
		t.Helper()
		b, _ := json.Marshal(args)
		res, err := e.a.Agents.Box.Call(ctx, agent, "tasks_schedule", b)
		var out tasks.Task
		if err != nil || json.Unmarshal([]byte(res.Text), &out) != nil {
			t.Fatal(res.Text, err)
		}
		got, err := e.a.Agents.Tasks.Get(ctx, out.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	mark := func(got tasks.Task, want string) {
		t.Helper()
		if got.Outside != want {
			t.Fatalf("%q, want %q", got.Outside, want)
		}
	}
	made := save(in("mail"), map[string]any{"name": "Look", "every": "daily", "prompt": "Look at the order"})
	mark(made, "mail")
	mark(save(in(""), map[string]any{"id": made.ID, "name": "Look twice", "every": "hourly", "prompt": "Look at the order"}), "mail")
	off, err := e.a.Agents.Tasks.SetEnabled(t.Context(), auth.Principal{Kind: "owner"}, made.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	mark(off, "mail")
	owners, err := e.a.Agents.Tasks.Update(t.Context(), auth.Principal{Kind: "owner"}, made.ID, tasks.Input{Name: "Mine", Kind: tasks.KindAgent, Every: "daily", Prompt: "Look at the order"})
	if err != nil {
		t.Fatal(err)
	}
	mark(owners, "mail")
	mark(save(in(""), map[string]any{"id": made.ID, "name": "Look", "every": "daily", "prompt": "Look at the weather"}), "")
	mark(save(in("sms"), map[string]any{"id": made.ID, "name": "Look", "every": "daily", "prompt": "Look at the order"}), "sms")

	if _, err := e.a.Agents.Skills.Save(t.Context(), "plain", scripthost.Files{"index.ts": plainSkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("plain")
	for outside, every := range map[string]string{"mail": "daily", "": "weekly"} {
		made := save(in(outside), map[string]any{"name": "Say", "every": every, "skill": "plain#say", "params": map[string]any{"event": map[string]string{"id": "m_1"}}})
		if _, err := e.a.Agents.Tasks.RunNow(t.Context(), auth.Principal{Kind: "owner"}, made.ID); err != nil {
			t.Fatal(err)
		}
		got, err := e.a.Agents.Tasks.Get(t.Context(), made.ID)
		if err != nil {
			t.Fatal(err)
		}
		if steered := e.a.steered(t.Context(), got.LastRunID); steered != (outside != "") {
			t.Fatalf("%q: %v", outside, steered)
		}
	}
}
