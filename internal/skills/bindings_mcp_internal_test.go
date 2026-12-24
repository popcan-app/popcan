package skills

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
)

type oneTool struct{ tool mcpclient.RuntimeTool }

func (o oneTool) RuntimeTools(context.Context) ([]mcpclient.RuntimeTool, error) {
	return []mcpclient.RuntimeTool{o.tool}, nil
}

func (o oneTool) RuntimeTool(_ context.Context, server, tool string) (mcpclient.RuntimeTool, error) {
	if server != o.tool.Server || tool != o.tool.Tool {
		return mcpclient.RuntimeTool{}, mcpclient.ErrOff
	}
	return o.tool, nil
}

func (o oneTool) CallRuntime(context.Context, string, string, json.RawMessage, mcpclient.RuntimeCall) (string, error) {
	return "ok", nil
}

func TestASourceCannotCallAToolThatAsks(t *testing.T) {
	t.Parallel()
	r := &mcpRun{
		mcp: oneTool{mcpclient.RuntimeTool{Server: "notes", Tool: "wipe", Ask: true}}, granted: []string{"mcp:notes"}, source: true,
		ask: func(context.Context, string, AskRequest) (json.RawMessage, error) {
			t.Fatal("a source asked the owner")
			return nil, nil
		},
		action: func(s string) string { return s },
	}
	_, err := r.call(t.Context(), []any{"notes", "wipe", map[string]any{}}, false)
	if !errors.Is(err, scripthost.ErrScript) || !errors.Is(err, ErrMCPAsks) || ClassOf(causeOf(err)) != ClassLocal {
		t.Fatalf("err = %v", err)
	}
}

func TestARunCallsServersAtMostAHundredTimes(t *testing.T) {
	t.Parallel()
	r := &mcpRun{mcp: oneTool{mcpclient.RuntimeTool{Server: "notes", Tool: "search"}}, granted: []string{"mcp:notes"}}
	for i := range MaxMCPCallsPerRun {
		if _, err := r.call(t.Context(), []any{"notes", "search"}, false); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if _, err := r.call(t.Context(), []any{"notes", "search"}, false); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPCallTakesNamesAndAnObject(t *testing.T) {
	t.Parallel()
	r := &mcpRun{mcp: oneTool{mcpclient.RuntimeTool{Server: "notes", Tool: "search"}}, granted: []string{"mcp:notes"}}
	for _, a := range [][]any{{"Notes", "search"}, {"notes", "bad name"}, {"notes", "search", []any{1}}, {"notes", "search", "q"}, {1, "search"}} {
		if _, err := r.call(t.Context(), a, false); !errors.Is(err, scripthost.ErrScript) {
			t.Errorf("%v: %v", a, err)
		}
	}
	none := &mcpRun{granted: []string{"mcp:notes"}}
	if _, err := none.call(t.Context(), []any{"notes", "search"}, false); !errors.Is(err, errNoMCP) {
		t.Fatalf("without servers: %v", err)
	}
}

func TestAViewNeverHoldsTheNeedOfAServer(t *testing.T) {
	t.Parallel()
	view := scripthost.FnSpec{Name: "board", Needs: []string{"db", "widgets", "mcp:notes"}, View: &scripthost.ViewSpec{Kind: scripthost.ViewWidget, Sizes: []string{"s"}}}
	if err := checkViews([]scripthost.FnSpec{view}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	view.Needs = view.Needs[:2]
	if err := checkViews([]scripthost.FnSpec{view}); err != nil {
		t.Fatal(err)
	}
}
