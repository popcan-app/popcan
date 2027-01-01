package agent_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
)

const nudge = "since the owner last got anything"

func silent(id, name, input string) agent.Response {
	r := toolUse(id, name, input)
	r.Content = r.Content[1:]
	return r
}

func nudged(v agent.ChatView) []int {
	var at []int
	n := 0
	for _, it := range v.Items {
		if it.Tool == nil {
			continue
		}
		if n++; strings.Contains(it.Tool.Output, nudge) {
			at = append(at, n)
		}
	}
	return at
}

func TestAnAgentThatOnlyLooksIsReminded(t *testing.T) {
	e := setup(t)
	e.change(func(s *agent.Settings) { s.DailyBudget = 100_000 })
	for i := range 30 {
		e.model.turns = append(e.model.turns, silent(fmt.Sprint("tu_", i), "device_ui_tree", `{}`))
	}
	_, v := run(t, e, "What is my balance?")
	if got := nudged(v); !slices.Equal(got, []int{25}) {
		t.Fatal(got)
	}
	for _, it := range v.Items {
		if it.Tool != nil && it.Tool.Status != "ok" {
			t.Fatalf("%+v", it.Tool)
		}
	}
	e.model.turns = nil
	for i := range 30 {
		say := silent
		if i == 15 {
			say = toolUse
		}
		e.model.turns = append(e.model.turns, say(fmt.Sprint("tu_", i), "device_ui_tree", `{}`))
	}
	if _, v = run(t, e, "What is my balance?"); len(nudged(v)) != 0 {
		t.Fatal("reminded although the owner got a line")
	}
}

func TestAnAgentAppThatOnlyLooksIsReminded(t *testing.T) {
	for _, writes := range []bool{false, true} {
		x := external(t)
		x.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "inbox.write"} })
		x.script(func(c *fake.CLI) {
			for i := range 80 {
				if writes && i%20 == 19 {
					c.Use("ask_owner", `{"question":"Which one?"}`)
				}
				c.Use("device_status", `{}`)
			}
			c.End("done", 0)
		})
		v := x.send(t, x.chat(t).ID, "What is my balance?")
		want := []int{25, 75}
		if writes {
			want = nil
		}
		if got := nudged(v); !slices.Equal(got, want) {
			t.Fatal(writes, got)
		}
	}
}

func TestTheAgentReadsAMessageAtItsNextStep(t *testing.T) {
	e, c, ctx := gated(t)
	e.model.turns = []agent.Response{toolUse("tu_1", "device_ui_tree", `{}`)}
	f, err := e.svc.Upload(ctx, "owner", "a.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Only the green ones", agent.Attached{By: "owner", IDs: []string{f.ID}}); err != nil {
		t.Fatal(err)
	}
	close(e.model.gate)
	until(t, "done", func() bool { return len(e.svc.Live()) == 0 })
	if len(e.model.seen) != 2 {
		t.Fatal(len(e.model.seen), "requests")
	}
	m := e.model.seen[1].Messages
	last := m[len(m)-1].Content
	if len(last) != 3 || last[0].Type != agent.BlockToolResult || last[1].Text != "Only the green ones" || !strings.Contains(last[2].Text, "a.txt") {
		t.Fatalf("%+v", last)
	}
	v, _ := e.svc.View(ctx, c.ID)
	if got := said(t, e, c.ID); !slices.Equal(got, []string{"First", "Only the green ones"}) || v.Queued != nil {
		t.Fatal(got, v.Queued)
	}
}

func TestAnAgentAppReadsAMessageAtItsNextStep(t *testing.T) {
	x := external(t)
	id := x.chat(t).ID
	ctx := agent.OwnerWrote(t.Context())
	var answers, prompts []string
	x.script(func(c *fake.CLI) {
		prompts = append(prompts, c.Turn.Prompt)
		c.Session("s1")
		c.Usage(3, 5)
		if _, err := x.svc.SendOrQueue(ctx, id, "Only the green ones", agent.Attached{}); err != nil {
			t.Error(err)
		}
		for range 2 {
			text, _ := c.Use("device_status", `{}`)
			answers = append(answers, text)
		}
		c.Say("Done.")
		c.End("done", 0)
	})
	v := x.send(t, id, "First")
	key := regexp.MustCompile(`<owner-message key="([a-z0-9]{16})">`).FindStringSubmatch(prompts[0])
	if len(prompts) != 1 || key == nil {
		t.Fatal(prompts)
	}
	if !strings.HasPrefix(answers[0], key[0]+"\nOnly the green ones\n</owner-message>\n\n") || strings.Contains(answers[1], "owner-message") {
		t.Fatal(answers)
	}
	var roles []string
	for _, it := range v.Items {
		roles = append(roles, it.Role)
		if it.Tool != nil && (it.Tool.Status != "ok" || strings.Contains(it.Tool.Output, "owner-message")) {
			t.Fatalf("%+v", it.Tool)
		}
	}
	if strings.Join(roles, ",") != "you,tool,you,tool,agent" || v.Items[2].Text != "Only the green ones" || v.Queued != nil {
		t.Fatalf("%v %+v", roles, v.Queued)
	}
}

func TestAMessageInALostAnswerStaysInLine(t *testing.T) {
	x := external(t)
	id := x.chat(t).ID
	ctx := agent.OwnerWrote(t.Context())
	runs := 0
	x.script(func(c *fake.CLI) {
		if runs++; runs == 1 {
			if _, err := x.svc.SendOrQueue(ctx, id, "Only the green ones", agent.Attached{}); err != nil {
				t.Error(err)
			}
			c.Tells = func(string) string { return "" }
			c.Use("device_status", `{}`)
		}
		c.End("done", 0)
	})
	x.send(t, id, "First")
	until(t, "the message goes out as the next one", func() bool { return len(x.svc.Live()) == 0 && len(said(t, x.env, id)) == 2 })
	if runs != 2 {
		t.Fatal(runs)
	}
}
