package mcp_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type growing struct{ called bool }

func (g *growing) Tools() []toolbox.Tool {
	out := []toolbox.Tool{{Name: "first", Schema: json.RawMessage(`{"type":"object"}`)}}
	if g.called {
		out = append(out, toolbox.Tool{Name: "second", Schema: json.RawMessage(`{"type":"object"}`)})
	}
	return out
}

func (g *growing) Call(_ context.Context, name string, args json.RawMessage) (toolbox.Result, bool) {
	g.called = true
	return toolbox.Result{Text: name + string(args)}, true
}

func TestRunHandler(t *testing.T) {
	h, end := mcp.RunHandler(&growing{}, map[string]any{"vendor/x": 5}, "")
	defer end()
	srv := httptest.NewServer(h)
	defer srv.Close()
	changed := make(chan struct{}, 4)
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, &sdk.ClientOptions{ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { changed <- struct{}{} }})
	cs, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: srv.URL, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: "first", Arguments: map[string]any{"a": 1}})
	if err != nil || !res.IsError || res.Content[0].(*sdk.TextContent).Text != `first{"a":1}` {
		t.Fatalf("%+v %v", res, err)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("the new tool was not announced")
	}
	l, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(l.Tools) != 2 || l.Tools[0].Meta["vendor/x"] == nil {
		t.Fatal(l, err)
	}
}
