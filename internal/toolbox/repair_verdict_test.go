package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type heardVerdicts struct {
	chat string
	got  toolbox.RepairVerdict
}

func (h *heardVerdicts) State(_ context.Context, chat string) (toolbox.RepairState, error) {
	if chat != "chat_1" {
		return toolbox.RepairState{}, toolbox.ErrNoRepair
	}
	st := toolbox.RepairState{ID: "rep_1", Skill: "promo", Ref: "promo#offers", Run: "run_1", Status: "running", Check: []string{"weaker"}}
	if h.chat != "" {
		st.Verdict = &h.got
	}
	return st, nil
}

func (h *heardVerdicts) Verdict(_ context.Context, chat string, v toolbox.RepairVerdict) error {
	if chat != "chat_1" {
		return toolbox.ErrNoRepair
	}
	h.chat, h.got = chat, v
	return nil
}

func TestRepairVerdict(t *testing.T) {
	t.Parallel()
	agentCaller := toolbox.Caller{Kind: "agent", ID: "builtin", Can: func(s string) bool { return s == "skills.draft" }}
	none, err := toolbox.Default(toolbox.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(none.List(agentCaller), func(x toolbox.Tool) bool { return x.Name == "repair_verdict" }) {
		t.Fatal("the tool exists without repairs")
	}
	h := &heardVerdicts{}
	box, err := toolbox.Default(toolbox.Deps{Repairs: h})
	if err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"verdict":"upstream","cause":"The site is down","next":"Wait"}`)
	if _, err := box.Call(t.Context(), agentCaller, "repair_verdict", args); !errors.Is(err, toolbox.ErrNoRepair) {
		t.Fatalf("outside a chat: %v", err)
	}
	if _, err := box.Call(chatref.With(t.Context(), chatref.Ref{Chat: "chat_2"}), agentCaller, "repair_verdict", args); !errors.Is(err, toolbox.ErrNoRepair) || !strings.Contains(toolbox.Message(err), "repairs nothing") {
		t.Fatalf("in another chat: %v", err)
	}
	r, err := box.Call(chatref.With(t.Context(), chatref.Ref{Chat: "chat_1"}), agentCaller, "repair_verdict", args)
	if err != nil || h.got.Verdict != "upstream" || h.got.Cause != "The site is down" || h.got.Next != "Wait" || !strings.Contains(r.Text, "Recorded") {
		t.Fatalf("%+v %+v %v", r, h.got, err)
	}
	if _, err := box.Call(t.Context(), toolbox.Caller{Kind: "agent", ID: "builtin", Can: func(string) bool { return false }}, "repair_verdict", args); err == nil {
		t.Fatal("a caller without skills.draft gave a verdict")
	}
	var card struct {
		Card struct {
			ID      string                 `json:"id"`
			Skill   string                 `json:"skill"`
			Status  string                 `json:"status"`
			Verdict *toolbox.RepairVerdict `json:"verdict"`
			Link    string                 `json:"link"`
			Check   []string               `json:"check"`
		} `json:"card"`
	}
	if r.Card == nil || r.Card.Name != "repair" || json.Unmarshal(r.Card.Data, &card) != nil {
		t.Fatalf("no repair card: %+v", r.Card)
	}
	if c := card.Card; c.ID != "rep_1" || c.Skill != "promo" || c.Status != "running" || c.Verdict == nil || c.Verdict.Verdict != "upstream" || c.Link != "/skills/promo" || len(c.Check) != 1 {
		t.Fatalf("%+v", c)
	}
}

func TestTheRepairCardReadsOnlyItsOwnChat(t *testing.T) {
	t.Parallel()
	reader := toolbox.Caller{Kind: "agent", ID: "builtin", Can: func(s string) bool { return s == "skills.read" }}
	box, err := toolbox.Default(toolbox.Deps{Repairs: &heardVerdicts{}})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(box.List(reader), func(x toolbox.Tool) bool { return x.Name == toolbox.RepairCard }) {
		t.Fatal("a model is offered the card's own tool")
	}
	for _, ctx := range []context.Context{t.Context(), chatref.With(t.Context(), chatref.Ref{Chat: "chat_2"})} {
		if _, err := box.Call(ctx, reader, toolbox.RepairCard, json.RawMessage(`{}`)); !errors.Is(err, toolbox.ErrNoRepair) {
			t.Fatalf("another chat read a repair: %v", err)
		}
	}
	r, err := box.Call(chatref.With(t.Context(), chatref.Ref{Chat: "chat_1"}), reader, toolbox.RepairCard, json.RawMessage(`{}`))
	if err != nil || r.Card == nil || !strings.Contains(string(r.Card.Data), `"status":"running"`) || !strings.Contains(r.Text, "rep_1") {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := box.Call(chatref.With(t.Context(), chatref.Ref{Chat: "chat_1"}), toolbox.Caller{Kind: "agent", ID: "builtin", Can: func(string) bool { return false }}, toolbox.RepairCard, json.RawMessage(`{}`)); err == nil {
		t.Fatal("a caller without skills.read read a repair")
	}
}

func (h *heardVerdicts) Earlier(_ context.Context, ref string) []toolbox.RepairState {
	return []toolbox.RepairState{{ID: "rep_0", Ref: ref, Status: "unfixed", Verdict: &toolbox.RepairVerdict{Verdict: "unfixed", Cause: "The list moved", Tried: "Another tab"}}}
}

func (h *heardVerdicts) Report(_ context.Context, weeks int) (json.RawMessage, error) {
	return json.Marshal([]map[string]any{{"skill": "promo", "weeks": weeks}})
}

func TestTheReportOfRunsIsForTheOwnersAgents(t *testing.T) {
	t.Parallel()
	box, err := toolbox.Default(toolbox.Deps{Repairs: &heardVerdicts{}})
	if err != nil {
		t.Fatal(err)
	}
	can := func(s string) bool { return s == "skills.read" }
	for name, c := range map[string]struct {
		caller toolbox.Caller
		ok     bool
	}{
		"the owner":                    {toolbox.Caller{Kind: "owner"}, true},
		"the built-in agent":           {toolbox.Caller{Kind: "agent", ID: "builtin", Can: can}, true},
		"the agent in a client's chat": {toolbox.Caller{Kind: "agent", ID: "tok_1", Client: "tok_1", Can: can}, false},
		"a program with a token":       {toolbox.Caller{Kind: "token", ID: "tok_1", Can: can}, false},
	} {
		res, err := box.Call(t.Context(), c.caller, "runs_report", json.RawMessage(`{"weeks":2}`))
		if c.ok != (err == nil) || c.ok != strings.Contains(res.Text, `"weeks":2`) {
			t.Errorf("%s: %q %v", name, res.Text, err)
		}
	}
}
