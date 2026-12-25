package toolbox

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

// readyTools are Popcan's own tools the owner may put on the closed list of a caller from outside: the arguments that
// can be fixed there, and those a fixed one takes away because they would lead around it.
var readyTools = map[string]struct{ fixes, hides []string }{
	"calendar_list": {fixes: []string{"calendar"}},
	"calendar_save": {fixes: []string{"calendar"}},
	"contacts_list": {fixes: []string{"favorites", "query"}, hides: []string{"id"}},
	"mail_read":     {fixes: []string{"mailbox"}},
	"mail_search":   {fixes: []string{"mailbox", "query"}},
	"mail_send":     {fixes: []string{"mailbox", "subject", "to"}, hides: []string{"cc", "reply"}},
	"wallet_list":   {fixes: []string{"kind"}, hides: []string{"parent"}},
}

// ReadyTool is one of Popcan's own tools as an entry for a closed list.
type ReadyTool struct {
	Name        string
	Description string
	Schema      json.RawMessage
	Mutates     bool
	Fixes       []string
}

// Ready are the ready tools this server has, by name.
func (b *Box) Ready() []ReadyTool {
	var out []ReadyTool
	for _, name := range slices.Sorted(maps.Keys(readyTools)) {
		if t, ok := b.ready(name); ok {
			out = append(out, ReadyTool{Name: name, Description: t.Description, Schema: t.Schema, Mutates: t.Mutates, Fixes: readyTools[name].fixes})
		}
	}
	return out
}

func (b *Box) ready(name string) (Tool, bool) {
	if _, ok := readyTools[name]; !ok {
		return Tool{}, false
	}
	t, ok := b.Find(name)
	if !ok {
		return Tool{}, false
	}
	return Caller{Lite: true, ready: name}.offered(t)
}

// ReadyInput is a ready tool's input once these arguments are fixed.
func (b *Box) ReadyInput(name string, fixed map[string]json.RawMessage) (json.RawMessage, error) {
	t, ok := b.ready(name)
	if !ok {
		return nil, ErrUnknownTool
	}
	for k, v := range fixed {
		var text string
		if !slices.Contains(readyTools[name].fixes, k) || json.Unmarshal(v, &text) == nil && strings.TrimSpace(text) == "" {
			return nil, ErrArgs
		}
	}
	return FixInput(t.Schema, fixed, readyTools[name].hides)
}

// CallReady runs a ready tool for a caller that has nothing but it.
func (b *Box) CallReady(ctx context.Context, c Caller, name string, args json.RawMessage) (Result, error) {
	t, ok := b.ready(name)
	if !ok {
		return Result{}, ErrUnknownTool
	}
	c.Lite, c.Unattended, c.ready = true, true, name
	c.Holds = func(scope string) bool { return scope == t.Scope }
	c.Can = c.Holds
	res, err := b.Call(ctx, c, name, args)
	res.Card = nil
	return res, err
}

// FunctionInput is the input of a tool that runs a skill function, and whether the function's parameters go under one argument "params".
func FunctionInput(params json.RawMessage) (schema json.RawMessage, wrapped bool) {
	return functionSchema(params)
}

// FixInput checks the fixed arguments and takes them out of an input, with those they hide.
func FixInput(schema json.RawMessage, fixed map[string]json.RawMessage, hides []string) (json.RawMessage, error) {
	if len(fixed) == 0 {
		return schema, nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var all map[string]json.RawMessage
	if json.Unmarshal(schema, &s) != nil || json.Unmarshal(schema, &all) != nil {
		return nil, ErrArgs
	}
	gone := slices.Concat(slices.Collect(maps.Keys(fixed)), hides)
	for k, v := range fixed {
		p, ok := s.Properties[k]
		if !ok || scripthost.ValidateArgs(p, v, MaxArgsBytes) != nil {
			return nil, ErrArgs
		}
	}
	out := map[string]any{}
	for k, v := range all {
		out[k] = v
	}
	maps.DeleteFunc(s.Properties, func(k string, _ json.RawMessage) bool { return slices.Contains(gone, k) })
	out["properties"] = s.Properties
	delete(out, "required")
	if left := slices.DeleteFunc(s.Required, func(k string) bool { return slices.Contains(gone, k) }); len(left) > 0 {
		out["required"] = left
	}
	return json.Marshal(out)
}
