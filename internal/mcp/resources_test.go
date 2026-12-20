package mcp_test

import (
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/scripthost"
)

var devScopes = []string{"mcp.use", "skills.read", "skills.run", "skills.draft"}

func TestWorkspaceResources(t *testing.T) {
	e, sk := liveSetup(t)
	for i := range 60 {
		if _, err := sk.Save(t.Context(), fmt.Sprintf("greeter-%d", i), scripthost.Files{"index.ts": greeting}, "x", "owner"); err != nil {
			t.Fatal(err)
		}
	}
	_, token, err := e.auth.CreateAPIToken(t.Context(), "Dev", devScopes)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := connect(t, e, token)
	if err != nil {
		t.Fatal(err)
	}
	first, err := cs.ListResources(t.Context(), nil)
	if err != nil || len(first.Resources) != 50 || first.NextCursor == "" {
		t.Fatalf("%+v %v", first, err)
	}
	seen := map[string]bool{}
	for r, err := range cs.Resources(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if seen[r.URI] {
			t.Error(r.URI, "is listed twice")
		}
		seen[r.URI] = true
	}
	if !seen["popcan://workspace/AGENTS.md"] || !seen["popcan://workspace/workflows/greeter-9/index.ts"] || len(seen) < 63 {
		t.Error(len(seen))
	}
	if _, err := cs.ListResources(t.Context(), &sdk.ListResourcesParams{Cursor: "-5"}); err == nil {
		t.Error("a made-up cursor was taken")
	}
	res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "popcan://workspace/workflows/greeter-9/index.ts"})
	if err != nil || len(res.Contents) != 1 || !strings.Contains(res.Contents[0].Text, "Say hello") || !strings.Contains(res.Contents[0].Text, "<workspace-file>") {
		t.Errorf("%+v %v", res, err)
	}
	if res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "popcan://workspace/workflows/greeter-9/index.ts?line=2"}); err != nil || strings.Contains(res.Contents[0].Text, "import") {
		t.Errorf("%+v %v", res, err)
	}
	if _, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "popcan://workspace/nothing"}); err == nil {
		t.Error("a file that does not exist was read")
	}
	temps, err := cs.ListResourceTemplates(t.Context(), nil)
	if err != nil || len(temps.ResourceTemplates) != 3 {
		t.Errorf("%+v %v", temps, err)
	}
	if res, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "popcan://examples/weather-now"}); err != nil || !strings.Contains(res.Contents[0].Text, "## index.tsx") {
		t.Errorf("%+v %v", res, err)
	}
	ps, err := cs.ListPrompts(t.Context(), nil)
	if err != nil || len(ps.Prompts) != 2 {
		t.Fatalf("%+v %v", ps, err)
	}
	got, err := cs.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "create-skill", Arguments: map[string]string{"goal": "Water the plants"}})
	if err != nil || len(got.Messages) != 1 || !strings.Contains(got.Messages[0].Content.(*sdk.TextContent).Text, "Water the plants") {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := cs.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "fix-last-run"}); err == nil || !strings.Contains(err.Error(), "none of your last runs failed") {
		t.Error(err)
	}
}

func TestLiteTokensGetNoTexts(t *testing.T) {
	e, sk := liveSetup(t)
	addGreeter(t, sk)
	_, token, _, err := e.auth.CreateOwnerToken(t.Context(), "Lite", devScopes, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := connect(t, e, token)
	if err != nil {
		t.Fatal(err)
	}
	for r, err := range cs.Resources(t.Context(), nil) {
		if err == nil && !strings.HasPrefix(r.URI, "ui://popcan/") {
			t.Error("a lite token is told of", r.URI)
		}
	}
	if temps, err := cs.ListResourceTemplates(t.Context(), nil); err == nil && len(temps.ResourceTemplates) > 0 {
		t.Error("a lite token has templates")
	}
	if ps, err := cs.ListPrompts(t.Context(), nil); err == nil && len(ps.Prompts) > 0 {
		t.Error("a lite token has prompts")
	}
	if _, err := cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "popcan://workspace/AGENTS.md"}); err == nil {
		t.Error("a lite token read the workspace")
	}
	if _, err := cs.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "create-skill", Arguments: map[string]string{"goal": "x"}}); err == nil {
		t.Error("a lite token got a prompt")
	}
}
