package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/toolbox"
)

// RunTools is what one agent run may see and call. The owner of the run enforces every check inside Call.
type RunTools interface {
	Tools() []toolbox.Tool
	// Call reports a failure the agent should read as failed, with its message as the result's text.
	Call(ctx context.Context, name string, args json.RawMessage) (res toolbox.Result, failed bool)
}

// RunHandler serves the tools of one run, with no sign-in of its own: the caller has matched the run's token.
// Tools that appear during the run are announced to the client.
func RunHandler(rt RunTools, meta map[string]any, version string) http.Handler {
	if version == "" {
		version = "dev"
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "popcan", Version: version}, &sdk.ServerOptions{Instructions: instructions})
	var mu sync.Mutex
	listed := map[string]bool{}
	var announce func()
	announce = func() {
		mu.Lock()
		defer mu.Unlock()
		for _, t := range rt.Tools() {
			if listed[t.Name] {
				continue
			}
			listed[t.Name] = true
			tool := describe(t)
			tool.Meta = meta
			name := t.Name
			s.AddTool(tool, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				res, failed := rt.Call(ctx, name, arguments(req))
				announce()
				out := toResult(res, nil)
				out.IsError = failed
				return out, nil
			})
		}
	}
	announce()
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, &sdk.StreamableHTTPOptions{
		MaxRequestBodyBytes:        MaxBodyBytes,
		DisableLocalhostProtection: true,
	})
}
