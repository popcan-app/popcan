package toolbox

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
	"github.com/popcan-app/popcan/internal/work"
)

type (
	stubRunner        struct{ Runner }
	stubSandbox       struct{ agenttools.Sandbox }
	stubTraffic       struct{ Traffic }
	stubAsker         struct{ Asker }
	stubNotifications struct{ Notifications }
)

func everyTool(t *testing.T) []Tool {
	t.Helper()
	b, err := Default(Deps{
		Skills: &skills.Service{}, Runs: stubRunner{}, Fetch: &fetch.Client{}, Widgets: &widgets.Service{}, Wallet: &wallet.Service{},
		Assets: &assets.Service{}, Data: &agentdata.Store{}, Sandbox: stubSandbox{}, Works: &work.Service{}, Signals: &signals.Service{},
		Traffic: stubTraffic{}, Owner: stubAsker{}, Tasks: &tasks.Service{}, Notifications: stubNotifications{},
		Notify: func(context.Context, Caller, string, string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.tools
}

var subsetKeys = []string{"type", "description", "properties", "required", "additionalProperties", "items", "enum", "minLength", "maxLength", "minimum", "maximum", "minItems", "maxItems", "pattern"}

// subsetProblems lists what Gemini's function-calling schema handles badly or drops: anything outside
// single-typed, closed objects and typed arrays. Only a top-level parameter may be free-form.
func subsetProblems(at string, s map[string]any, top bool) []string {
	var out []string
	bad := func(format string, a ...any) { out = append(out, at+": "+fmt.Sprintf(format, a...)) }
	for k := range s {
		if !slices.Contains(subsetKeys, k) {
			bad("keyword %s", k)
		}
	}
	typ, isStr := s["type"].(string)
	props, _ := s["properties"].(map[string]any)
	switch {
	case s["type"] == nil && top && len(s) <= 1:
		return out
	case !isStr:
		bad("type must be one string, is %v", s["type"])
		return out
	case !slices.Contains([]string{"object", "array", "string", "integer", "number", "boolean"}, typ):
		bad("type %s", typ)
	}
	if e, ok := s["enum"].([]any); ok && (typ != "string" || slices.ContainsFunc(e, func(v any) bool { _, ok := v.(string); return !ok })) {
		bad("enum of non-strings")
	}
	if ap, ok := s["additionalProperties"]; ok && ap != false {
		bad("additionalProperties must be false, is %v", ap)
	}
	switch typ {
	case "object":
		if len(props) == 0 && !top {
			bad("free-form object below the top level")
		}
		if len(props) > 0 && s["additionalProperties"] != false {
			bad("open object")
		}
		for _, k := range slices.Sorted(maps.Keys(props)) {
			p, ok := props[k].(map[string]any)
			if !ok {
				bad("property %s is not a schema", k)
				continue
			}
			out = append(out, subsetProblems(at+"."+k, p, at == "$")...)
		}
	case "array":
		items, ok := s["items"].(map[string]any)
		if !ok {
			bad("array without items")
			break
		}
		out = append(out, subsetProblems(at+"[]", items, false)...)
	}
	return out
}

// Widget blocks are a recursive union that the subset cannot spell out without $ref; widgets_schema answers it in full.
var openBlocks = []string{"widget_define $.definition.blocks[]: open object", "widget_preview $.definition.blocks[]: open object", "widget_update $.blocks[]: open object"}

func TestSchemasStayInTheCommonSubset(t *testing.T) {
	tools := everyTool(t)
	if len(tools) < 70 {
		t.Fatalf("only %d tools built", len(tools))
	}
	for _, tool := range tools {
		var s map[string]any
		if err := json.Unmarshal(tool.Schema, &s); err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		if s["type"] != "object" {
			t.Errorf("%s: root is not an object", tool.Name)
		}
		p := slices.DeleteFunc(subsetProblems("$", s, true), func(p string) bool { return slices.Contains(openBlocks, tool.Name+" "+p) })
		if len(p) > 0 {
			t.Errorf("%s:\n  %s", tool.Name, strings.Join(p, "\n  "))
		}
	}
}

func TestSubsetProblemsCatchesWhatGeminiDrops(t *testing.T) {
	for _, c := range []struct{ schema, want string }{
		{`{"type":"object","properties":{"a":{"type":["string","null"]}},"additionalProperties":false}`, "type must be one string"},
		{`{"type":"object","properties":{"a":{"anyOf":[{"type":"string"}]}},"additionalProperties":false}`, "keyword anyOf"},
		{`{"type":"object","properties":{"a":{"type":"array","items":{"type":"object"}}},"additionalProperties":false}`, "free-form object below the top level"},
		{`{"type":"object","properties":{"a":{"type":"array","items":{"description":"x"}}},"additionalProperties":false}`, "type must be one string"},
		{`{"type":"object","properties":{"a":{"type":"object","additionalProperties":{"type":"string"}}},"additionalProperties":false}`, "additionalProperties must be false"},
		{`{"type":"object","properties":{"a":{"type":"string","format":"uri"}},"additionalProperties":false}`, "keyword format"},
		{`{"type":"object","properties":{"a":{"type":"array"}},"additionalProperties":false}`, "array without items"},
		{`{"type":"object","properties":{"a":{"$ref":"#/$defs/x"}},"additionalProperties":false}`, "keyword $ref"},
	} {
		var s map[string]any
		if err := json.Unmarshal([]byte(c.schema), &s); err != nil {
			t.Fatal(err)
		}
		if p := strings.Join(subsetProblems("$", s, false), "; "); !strings.Contains(p, c.want) {
			t.Errorf("%s: %q, want %q", c.schema, p, c.want)
		}
	}
}
