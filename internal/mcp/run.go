package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"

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
// Tools that appear during the run are announced to the client. end closes the run's sessions without waiting for their calls.
func RunHandler(rt RunTools, meta map[string]any, version string) (h http.Handler, end func()) {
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
	stream := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, &sdk.StreamableHTTPOptions{
		MaxRequestBodyBytes:        MaxBodyBytes,
		DisableLocalhostProtection: true,
	})
	var ended atomic.Bool
	closeAll := func() {
		for ss := range s.Sessions() {
			go func() { _ = ss.Close() }()
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			stream.ServeHTTP(w, r)
			if ended.Load() {
				closeAll()
			}
		}), func() {
			ended.Store(true)
			closeAll()
		}
}
