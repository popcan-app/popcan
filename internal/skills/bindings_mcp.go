package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// MCPNeed, before the name of one of the owner's MCP servers, is the need to call its tools. Only the owner gives it.
	MCPNeed           = "mcp:"
	MaxMCPCallsPerRun = 100
)

var (
	ErrMCPAsks = errors.New("skills: this MCP tool asks the owner before every call, and a source runs on its own; switch ask off for it or call it from an action")
	errNoMCP   = fmt.Errorf("%w: MCP servers are not available on this server", scripthost.ErrScript)
)

type MCP interface {
	RuntimeTools(ctx context.Context) ([]mcpclient.RuntimeTool, error)
	RuntimeTool(ctx context.Context, server, tool string) (mcpclient.RuntimeTool, error)
	CallRuntime(ctx context.Context, server, tool string, args json.RawMessage, c mcpclient.RuntimeCall) (string, error)
}

func (s *Service) SetMCP(m MCP) { s.mcp.Store(&m) }

func (s *Service) mcpServers() MCP {
	if p := s.mcp.Load(); p != nil {
		return *p
	}
	return nil
}

const mcpCallJS = `function (server, tool, args) {
  var a = args === undefined ? {} : args;
  var r = this.__read(server, tool, a);
  return r && r.mutates === true && r.text === undefined ? this.__change(server, tool, a) : r;
}`

type mcpRun struct {
	mcp     MCP
	granted []string
	mutates bool
	source  bool
	ask     func(ctx context.Context, name string, r AskRequest) (json.RawMessage, error)
	action  func(what string) string
	hide    func([]byte) []byte
	calls   atomic.Int32
	mu      sync.Mutex
	// asked are the owner's yeses for calls of mutating tools, given in the reading half before any change of the run.
	asked map[string]int
}

func (r *mcpRun) module() scripthost.Module {
	return scripthost.Module{
		"call":     {JS: mcpCallJS},
		"__read":   {Call: func(ctx context.Context, a []any) (any, error) { return r.call(ctx, a, false) }},
		"__change": {Mutates: true, Call: func(ctx context.Context, a []any) (any, error) { return r.call(ctx, a, true) }},
	}
}

func mcpArgs(a []any) (server, tool string, args json.RawMessage, err error) {
	if server, err = str(a, 0); err != nil || !mcpclient.ValidServerName(server) {
		return "", "", nil, fmt.Errorf("%w: mcp.call takes the name of an MCP server the owner added, like \"notes\"", scripthost.ErrScript)
	}
	if tool, err = str(a, 1); err != nil || !mcpclient.ValidToolName(tool) {
		return "", "", nil, fmt.Errorf("%w: mcp.call takes the name of one of the server's tools", scripthost.ErrScript)
	}
	args = json.RawMessage("{}")
	if len(a) > 2 && a[2] != nil {
		if _, ok := a[2].(map[string]any); !ok {
			return "", "", nil, fmt.Errorf("%w: mcp.call takes the tool's arguments as an object", scripthost.ErrScript)
		}
		if args, err = json.Marshal(a[2]); err != nil {
			return "", "", nil, errArgs
		}
	}
	return server, tool, args, nil
}

func (r *mcpRun) call(ctx context.Context, a []any, mutating bool) (any, error) {
	server, tool, args, err := mcpArgs(a)
	if err != nil {
		return nil, err
	}
	if !scripthost.Granted(r.granted, MCPNeed+server) {
		return nil, fmt.Errorf("%w: mcp.call needs %s%s", scripthost.ErrCapability, MCPNeed, server)
	}
	if r.mcp == nil {
		return nil, errNoMCP
	}
	t, err := r.mcp.RuntimeTool(ctx, server, tool)
	if err != nil {
		return nil, mcpErr(err, server, tool)
	}
	key := mcpKey(server, tool, args)
	if t.Mutates && !mutating {
		if !r.mutates {
			return nil, fmt.Errorf("%w: mcp.call %s.%s: the owner marked this tool as changing things; add mutates: true to the function", scripthost.ErrMutates, server, tool)
		}
		if t.Ask {
			if err := r.askOwner(ctx, server, tool, args, key); err != nil {
				return nil, err
			}
			r.mu.Lock()
			if r.asked == nil {
				r.asked = map[string]int{}
			}
			r.asked[key]++
			r.mu.Unlock()
		}
		return map[string]any{"mutates": true}, nil
	}
	if r.calls.Add(1) > MaxMCPCallsPerRun {
		return nil, fmt.Errorf("%w: MCP calls per run", scripthost.ErrTooLarge)
	}
	if t.Ask && (!mutating || !r.takeAsked(key)) {
		if err := r.askOwner(ctx, server, tool, args, key); err != nil {
			return nil, err
		}
	}
	text, err := r.mcp.CallRuntime(ctx, server, tool, args, mcpclient.RuntimeCall{Mutating: mutating, Asked: t.Ask})
	switch {
	case errors.Is(err, mcpclient.ErrToolError):
		return map[string]any{"text": text, "failed": true}, nil
	case errors.Is(err, mcpclient.ErrMutates), errors.Is(err, mcpclient.ErrAsks):
		return nil, withCause(fmt.Errorf("%w: mcp.call %s.%s: the owner changed how this tool may be called just now; run it again", scripthost.ErrScript, server, tool), errMCPTurned)
	case err != nil:
		return nil, mcpErr(err, server, tool)
	}
	return map[string]any{"text": text, "failed": false}, nil
}

func mcpKey(server, tool string, args json.RawMessage) string {
	sum := sha256.Sum256(args)
	return server + " " + tool + " " + hex.EncodeToString(sum[:])
}

func (r *mcpRun) takeAsked(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asked[key] == 0 {
		return false
	}
	r.asked[key]--
	return true
}

func (r *mcpRun) askOwner(ctx context.Context, server, tool string, args json.RawMessage, key string) error {
	if r.source || r.ask == nil {
		return withCause(fmt.Errorf("%w: %s", scripthost.ErrScript, strings.TrimPrefix(ErrMCPAsks.Error(), "skills: ")), ErrMCPAsks)
	}
	details := args
	if r.hide != nil {
		details = r.hide(details)
	}
	_, err := r.ask(ctx, "mcp.call", AskRequest{
		Kind: AskConfirm, OnlyOwner: true,
		Title:   textcap.Line("Call "+tool+" of the MCP server "+server, maxAskTitle),
		Text:    "A skill calls a tool you set to ask before every call. Your answer covers this call with these arguments.",
		Action:  r.action("mcp " + key),
		Details: textcap.Clean(string(details), maxAskParams),
	})
	return err
}

// errMCPTurned is a tool the owner switched to ask or to changing things between its lookup and its call.
var errMCPTurned = errors.New("skills: the MCP tool changed during the call")

func mcpErr(err error, server, tool string) error {
	if errors.Is(err, mcpclient.ErrNoTool) {
		return fmt.Errorf("%w: mcp.call: the server %s has no tool %s; see .popcan/mcp/%s.d.ts", scripthost.ErrScript, server, tool, server)
	}
	for _, k := range []error{mcpclient.ErrOff, mcpclient.ErrGone, mcpclient.ErrAddress, mcpclient.ErrURL, mcpclient.ErrReach, mcpclient.ErrAuth, mcpclient.ErrSignIn, mcpclient.ErrSignInNew, mcpclient.ErrScope, mcpclient.ErrTooLarge, mcpclient.ErrAnswer, mcpclient.ErrCall, mcpclient.ErrTimeout, mcpclient.ErrStorage} {
		if errors.Is(err, k) {
			return withCause(fmt.Errorf("%w: %s", scripthost.ErrScript, strings.TrimPrefix(k.Error(), "mcpclient: ")), err)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return withCause(fmt.Errorf("%w: the MCP server failed", scripthost.ErrScript), err)
}

type mcpFixture struct {
	Text    string `json:"text"`
	Failed  bool   `json:"failed,omitempty"`
	Mutates bool   `json:"mutates,omitempty"`
}

// testMCPModule answers mcp.call from fixtures/mcp.json, keyed "server.tool"; nothing reaches a server.
func testMCPModule(files scripthost.Files) scripthost.Module {
	fx := map[string]mcpFixture{}
	if raw, ok := files["fixtures/mcp.json"]; ok {
		_ = json.Unmarshal([]byte(raw), &fx)
	}
	answer := func(a []any, mutating bool) (any, error) {
		server, tool, _, err := mcpArgs(a)
		if err != nil {
			return nil, err
		}
		f, ok := fx[server+"."+tool]
		if !ok {
			return nil, fmt.Errorf("%w: no answer for %s.%s in fixtures/mcp.json ({\"%s.%s\": {\"text\": \"...\"}})", scripthost.ErrScript, server, tool, server, tool)
		}
		if f.Mutates && !mutating {
			return map[string]any{"mutates": true}, nil
		}
		return map[string]any{"text": f.Text, "failed": f.Failed}, nil
	}
	return scripthost.Module{
		"call":     {JS: mcpCallJS},
		"__read":   {Call: func(_ context.Context, a []any) (any, error) { return answer(a, false) }},
		"__change": {Mutates: true, Call: func(_ context.Context, a []any) (any, error) { return answer(a, true) }},
	}
}
