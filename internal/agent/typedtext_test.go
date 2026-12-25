package agent_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
)

func TestTypedTextNeedsTheRightToCodes(t *testing.T) {
	e := setup(t)
	chat := newChat(t, e)
	const typed = "493817"
	call := func(name, in string) {
		id := name + "_" + in[:min(len(in), 20)]
		put(t, e, chat, "assistant", agent.Block{Type: agent.BlockToolUse, ID: id, Name: name, Input: json.RawMessage(in)})
		put(t, e, chat, "user", result(id, `{"changed":["`+typed+`"]}`, png(3)))
	}
	call("device_text", `{"text":"`+typed+`"}`)
	call("device_act", `{"selector":{"text":"Code"},"action":{"kind":"setText","text":"`+typed+`"}}`)
	call("device_act", `{"selector":{"text":"Code"},"action":{"kind":"setText","text":"`+typed+strings.Repeat("x", 2000)+`"}}`)
	hidden := 3
	call("device_act", `{"selector":{"text":"Next"},"action":{"kind":"click"}}`)
	call("device_tap", `{"x":1,"y":2}`)

	can := func(scopes ...string) func(string) bool {
		return func(s string) bool { return slices.Contains(scopes, s) }
	}
	without, with := can("devices.control"), can("devices.control", "codes.read")
	v := from(t, e, chat, 0)
	e.svc.HideOutputs(&v, without)
	for i, it := range v.Items {
		shown := it.Tool.Args != nil || it.Tool.Output != "" || it.Tool.Summary != "" || it.Tool.Images != 0
		if shown != (i >= hidden) || it.Tool.Status != "ok" {
			t.Errorf("%d: %+v", i, it.Tool)
		}
		_, _, err := e.svc.Image(t.Context(), without, chat, it.ID, 0)
		if gone := errors.Is(err, agent.ErrNotFound); gone != (i < hidden) {
			t.Errorf("%d: the picture: %v", i, err)
		}
	}
	v = from(t, e, chat, 0)
	e.svc.HideOutputs(&v, with)
	for i, it := range v.Items {
		if it.Tool.Args == nil || it.Tool.Output == "" || it.Tool.Images != 1 {
			t.Errorf("%d: hidden from a token with both rights: %+v", i, it.Tool)
		}
	}
}

func TestWhatAFunctionIsGivenNeedsTheRightToCodes(t *testing.T) {
	e := setup(t)
	for _, name := range []string{"skills_call", "functions_call", "skills_dryrun"} {
		for _, may := range []bool{true, false} {
			call := &agent.ChatToolCall{Name: name, Args: json.RawMessage(`{"params":{"code":"493817"}}`), Output: "{}"}
			v := agent.ChatView{Items: []agent.ChatItem{{Tool: call}}}
			e.svc.HideOutputs(&v, func(s string) bool { return may || s != "codes.read" })
			if (call.Args != nil) != may || call.Output != "{}" {
				t.Errorf("%s, codes %v: %+v", name, may, call)
			}
		}
	}
}
