package mcp

import (
	"context"
	"encoding/json"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestACodeThatAllowsSomethingNeedsAClientKnownToShowCards(t *testing.T) {
	says := &sdk.ClientCapabilities{}
	says.AddExtension(ExtensionUI, map[string]any{"mimeTypes": []any{CardMIME}})
	for name, tc := range map[string]struct {
		caps               *sdk.ClientCapabilities
		marked             bool
		question, confirms bool
	}{
		"the client says it shows cards":     {says, false, true, true},
		"the client says nothing of cards":   {&sdk.ClientCapabilities{}, false, false, false},
		"the server cannot know":             {nil, false, true, false},
		"the owner vouches":                  {nil, true, true, true},
		"the owner vouches against its word": {&sdk.ClientCapabilities{}, true, true, true},
	} {
		c := CallerFor(auth.Principal{Kind: "token", TokenID: "tok_1", Cards: tc.marked})
		for confirms, want := range map[bool]bool{false: tc.question, true: tc.confirms} {
			made := false
			out := &sdk.CallToolResult{}
			withCard(t.Context(), out, &toolbox.Card{Name: "ask", Data: json.RawMessage(`{}`), Confirms: confirms, Private: func(context.Context) map[string]any {
				made = true
				return map[string]any{"code": "x"}
			}}, supportFor(c, tc.caps))
			if made != want || (out.Meta["code"] != nil) != want {
				t.Errorf("%s, confirms=%v: made=%v meta=%v", name, confirms, made, out.Meta)
			}
		}
	}
}
