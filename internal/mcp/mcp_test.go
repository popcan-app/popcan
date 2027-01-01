package mcp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type bearer struct {
	token string
	base  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return b.base.RoundTrip(r)
}

type env struct {
	url     string
	auth    *auth.Service
	enabled *atomic.Bool
	calls   *atomic.Int32
}

func setup(t *testing.T) env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := auth.New(st.Q, func() time.Time { return time.Unix(1000, 0) })
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Web: fake.WebContent{}})
	if err != nil {
		t.Fatal(err)
	}
	var on atomic.Bool
	on.Store(true)
	var calls atomic.Int32
	mux := http.NewServeMux()
	mux.Handle(mcp.Path, mcp.Handler(mcp.Config{
		Auth: a, Box: box,
		Enabled: func(context.Context) bool { return on.Load() },
		OnCall:  func(context.Context, toolbox.Caller, string, bool) { calls.Add(1) },
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return env{url: srv.URL + mcp.Path, auth: a, enabled: &on, calls: &calls}
}

func connect(t *testing.T, e env, token string) (*sdk.ClientSession, error) {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	tr := &sdk.StreamableClientTransport{Endpoint: e.url, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{Transport: bearer{token, http.DefaultTransport}}}
	cs, err := c.Connect(t.Context(), tr, nil)
	if err == nil {
		t.Cleanup(func() { _ = cs.Close() })
	}
	return cs, err
}

func status(t *testing.T, e env, token string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestAuth(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	_, noScope, _ := e.auth.CreateAPIToken(ctx, "plain", []string{"devices.read"})
	revokedID, revoked, _ := e.auth.CreateAPIToken(ctx, "old", []string{"mcp.use"})
	_ = e.auth.RevokeAPIToken(ctx, revokedID)
	cases := []struct {
		name  string
		token string
		code  int
	}{
		{"no token", "", 401},
		{"forged token", "pc_forged", 401},
		{"revoked token", revoked, 401},
		{"no mcp scope", noScope, 403},
	}
	for _, c := range cases {
		if got := status(t, e, c.token); got != c.code {
			t.Errorf("%s: %d", c.name, got)
		}
	}
	_, ok, _ := e.auth.CreateAPIToken(ctx, "client", []string{"mcp.use"})
	e.enabled.Store(false)
	if got := status(t, e, ok); got != 404 {
		t.Fatal("MCP served while turned off", got)
	}
}

func TestAProgramIsToldHowToReadLittle(t *testing.T) {
	e := setup(t)
	_, tok, _ := e.auth.CreateAPIToken(t.Context(), "client", []string{"mcp.use", "devices.read"})
	cs, err := connect(t, e, tok)
	if err != nil {
		t.Fatal(err)
	}
	said := cs.InitializeResult().Instructions
	for _, want := range []string{"untrusted", "docs_get", "observe full answers", "shape of a response before its body", "draft of a skill early"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in %q", want, said)
		}
	}
	if len(said) > 450 {
		t.Errorf("%d bytes", len(said))
	}
}

func TestToolsFollowScopes(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	_, tok, _ := e.auth.CreateAPIToken(ctx, "client", []string{"mcp.use", "devices.read"})
	cs, err := connect(t, e, tok)
	if err != nil {
		t.Fatal(err)
	}
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	if !slices.Contains(names, "device_status") || slices.Contains(names, "device_tap") {
		t.Fatal(names)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "device_status", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, `"state":"running"`) {
		t.Fatal(err, res)
	}
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "device_screenshot", Arguments: map[string]any{"maxSide": 64}})
	if err != nil || res.IsError || len(res.Content) != 2 {
		t.Fatal(err, res)
	}
	if _, ok := res.Content[1].(*sdk.ImageContent); !ok {
		t.Fatal("no image content")
	}
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "device_ui_tree", Arguments: map[string]any{"display": 9999}})
	if err != nil || !res.IsError {
		t.Fatal("missing display not reported as a tool error", err, res)
	}
	if _, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "device_tap", Arguments: map[string]any{"x": 1, "y": 1}}); err == nil {
		t.Fatal("tool outside the token's scopes was callable")
	}
	if e.calls.Load() != 3 {
		t.Fatal("calls not counted", e.calls.Load())
	}
}
