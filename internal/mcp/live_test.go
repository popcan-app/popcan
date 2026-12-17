package mcp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const greeting = `import { fn, s } from "popcan"
export const meta = { name: "Greeter", needs: [] }
export const hello = fn({ why: "Say hello", needs: [], params: s.object({ name: s.string() }) }, (p) => "hello " + p.name)
`

func liveSetup(t *testing.T) (env, *skills.Service) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := auth.New(st.Q, time.Now)
	sk := skills.New(skills.MemoryRepo(time.Now), st.Q, runnertest.New(t), skills.Deps{}, time.Now)
	rs := runs.New(st.Q, sk, time.Now, runs.Config{})
	rs.Start(t.Context())
	t.Cleanup(func() { _ = rs.Close() })
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Wait: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(mcp.Path, mcp.Handler(mcp.Config{Auth: a, Box: box, Poll: 20 * time.Millisecond}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return env{url: srv.URL + mcp.Path, auth: a}, sk
}

func addGreeter(t *testing.T, sk *skills.Service) {
	t.Helper()
	ctx := t.Context()
	_, err := sk.Save(ctx, "greeter", scripthost.Files{"index.ts": greeting}, "x", "owner")
	if err != nil {
		t.Fatal(err)
	}
	r, err := sk.Review(ctx, "greeter")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sk.Approve(ctx, "greeter", []string{"hello"}, skills.Shown{TreeHash: r.TreeHash, ReviewHash: r.ReviewHash}); err != nil {
		t.Fatal(err)
	}
}

func listen(t *testing.T, e env, token, protocol string) (*sdk.ClientSession, chan struct{}) {
	t.Helper()
	heard := make(chan struct{}, 8)
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) { heard <- struct{}{} },
	})
	tr := &sdk.StreamableClientTransport{Endpoint: e.url, MaxRetries: -1, HTTPClient: &http.Client{Transport: bearer{token, http.DefaultTransport}}}
	cs, err := c.Connect(t.Context(), tr, &sdk.ClientSessionOptions{ProtocolVersion: protocol})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, heard
}

func TestLiteClientsHearAboutChangedTools(t *testing.T) {
	for _, protocol := range []string{"2026-07-28", "2025-11-25"} {
		t.Run(protocol, func(t *testing.T) {
			e, sk := liveSetup(t)
			ctx := t.Context()
			_, tok, _, err := e.auth.CreateOwnerToken(ctx, "phone", []string{"mcp.use", "skills.run"}, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			cs, heard := listen(t, e, tok, protocol)
			has := func() bool {
				l, err := cs.ListTools(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				return slices.ContainsFunc(l.Tools, func(x *sdk.Tool) bool { return x.Name == "greeter__hello" })
			}
			if has() {
				t.Fatal("listed too early")
			}
			time.Sleep(100 * time.Millisecond)
			addGreeter(t, sk)
			select {
			case <-heard:
			case <-time.After(10 * time.Second):
				t.Fatal("no tools/list_changed")
			}
			if !has() {
				t.Fatal("the new function is not listed")
			}
			res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "greeter__hello", Arguments: map[string]any{"name": "Ann"}})
			if err != nil || res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "hello Ann") {
				t.Fatalf("%v %+v", err, res)
			}
			if _, err := sk.Revoke(ctx, "greeter", "hello"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-heard:
			case <-time.After(10 * time.Second):
				t.Fatal("no tools/list_changed when a function went away")
			}
		})
	}
}

func openStream(t *testing.T, e env, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.url, nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestStreamsAreCappedAndEndWithTheToken(t *testing.T) {
	e, _ := liveSetup(t)
	ctx := t.Context()
	id, tok, _, _ := e.auth.CreateOwnerToken(ctx, "phone", []string{"mcp.use"}, 0, "")
	_, dev, _ := e.auth.CreateAPIToken(ctx, "dev", []string{"mcp.use"})
	if res := openStream(t, e, dev); res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatal(res.StatusCode)
	}
	var open []*http.Response
	for range 4 {
		res := openStream(t, e, tok)
		if res.StatusCode != http.StatusOK {
			t.Fatal(res.StatusCode)
		}
		open = append(open, res)
	}
	if res := openStream(t, e, tok); res.StatusCode != http.StatusTooManyRequests {
		t.Fatal("no cap on open streams", res.StatusCode)
	}
	if err := e.auth.RevokeAPIToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, res := range open {
			_, _ = res.Body.Read(make([]byte, 1))
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a stream outlived its token")
	}
}
