package agent_test

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
)

func TestToolsLearnThatAChatCameFromOutside(t *testing.T) {
	for _, c := range []struct{ source, event string }{
		{agent.SourceChat, ""}, {agent.SourceTask, hooks.Mail}, {agent.SourceRepair, hooks.SMS}, {agent.SourceRepair, skills.CallerService},
	} {
		e := setup(t)
		e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "inbox.write"} })
		e.model.turns = []agent.Response{toolUse("tu_1", "ask_owner", `{"question":"Which one?","options":["A","B"]}`)}
		chat, err := e.svc.CreateOn(t.Context(), "", c.source, "", c.event)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Send(t.Context(), chat.ID, "Go"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Wait(t.Context(), chat.ID, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		if refs := e.owner.refs; len(refs) != 1 || refs[0].Source != c.source || refs[0].Outside != c.event {
			t.Errorf("%+v: %+v", c, refs)
		}
	}
}

func TestTheChatOfAScheduleMadeFromOutsideKeepsTheMark(t *testing.T) {
	for _, c := range []struct {
		task tasks.Task
		want string
	}{
		{tasks.Task{Name: "A", Prompt: "Go"}, ""},
		{tasks.Task{Name: "A", Prompt: "Go", Outside: hooks.Mail}, hooks.Mail},
		{tasks.Task{Name: "A", Prompt: "Go", Outside: hooks.Mail, Fired: &hooks.Event{Kind: hooks.SMS}}, hooks.SMS},
	} {
		e := setup(t)
		e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "inbox.write"} })
		e.model.turns = []agent.Response{toolUse("tu_1", "ask_owner", `{"question":"Which one?","options":["A","B"]}`)}
		id, err := e.svc.RunTask(t.Context(), c.task, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Wait(t.Context(), id, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		if refs := e.owner.refs; len(refs) != 1 || refs[0].Outside != c.want || refs[0].Event != c.want {
			t.Errorf("%+v: %+v", c, refs)
		}
	}
}
