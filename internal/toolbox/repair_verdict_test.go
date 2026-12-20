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

func (h *heardVerdicts) Verdict(_ context.Context, chat string, v toolbox.RepairVerdict) error {
	if chat != "chat_1" {
		return toolbox.ErrNoRepair
	}
	h.chat, h.got = chat, v
	return nil
}

func TestRepairVerdict(t *testing.T) {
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
}
