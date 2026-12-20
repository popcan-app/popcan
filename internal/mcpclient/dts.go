package mcpclient

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxDeclBytes  = 64 << 10
	maxDeclDepth  = 6
	maxDeclKeys   = 64
	maxDeclUnion  = 32
	maxDeclNodes  = 2000
	looseArgsType = "Record<string, unknown>"
)

var (
	declKey     = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$-]{0,63}$`)
	declLiteral = regexp.MustCompile(`^[A-Za-z0-9_.:/@+-]{0,64}$`)
)

// DeclarationsFile is where the workspace shows the declarations of a server's tools.
func DeclarationsFile(server string) string { return "mcp/" + server + ".d.ts" }

// Declarations types the arguments of a server's tools for mcp.call, from the schemas the owner allowed.
// No title or description of the server reaches it; property names and string literals that are not short
// identifiers type loosely, and so does a schema past the caps.
func Declarations(server string, tools []RuntimeTool) string {
	var b strings.Builder
	b.WriteString("// Written by Popcan from the tools of the MCP server " + quote(server) + " that skills may call now.\n")
	b.WriteString("declare module \"popcan\" {\n  interface MCPTools {\n    " + quote(server) + ": {\n")
	for _, t := range tools {
		if t.Server != server {
			continue
		}
		args := looseArgsType
		if b.Len() < MaxDeclBytes {
			args = argsType(t.Schema)
		}
		if b.Len()+len(args) > MaxDeclBytes {
			args = looseArgsType
		}
		if c := docComment(t); c != "" {
			b.WriteString("      " + c + "\n")
		}
		b.WriteString("      " + quote(t.Tool) + ": " + args + "\n")
	}
	b.WriteString("    }\n  }\n}\n")
	return b.String()
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

func docComment(t RuntimeTool) string {
	parts := []string{}
	if t.Mutates {
		parts = append(parts, "The owner marked it as changing things: call it from a function with mutates: true.")
	}
	if t.Ask {
		parts = append(parts, "Every call waits for the owner's yes.")
	}
	if len(parts) == 0 {
		return ""
	}
	return "/** " + strings.Join(parts, " ") + " */"
}

func argsType(raw json.RawMessage) string {
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return looseArgsType
	}
	ty := &typer{left: maxDeclNodes}
	if t := ty.of(v, 0); strings.HasPrefix(t, "{") && ty.left > 0 {
		return t
	}
	return looseArgsType
}

type typer struct{ left int }

func (ty *typer) of(v any, depth int) string {
	ty.left--
	m, ok := v.(map[string]any)
	if !ok || depth > maxDeclDepth || ty.left <= 0 {
		return "unknown"
	}
	if c, ok := m["const"]; ok {
		if lit, ok := literal(c); ok {
			return lit
		}
		return "unknown"
	}
	if e, ok := m["enum"].([]any); ok {
		return union(e, literal)
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if list, ok := m[k].([]any); ok {
			return union(list, func(x any) (string, bool) { return ty.of(x, depth+1), true })
		}
	}
	switch t := m["type"].(type) {
	case string:
		return ty.name(t, m, depth)
	case []any:
		return union(t, func(x any) (string, bool) {
			s, ok := x.(string)
			return ty.name(s, m, depth), ok
		})
	}
	if _, ok := m["properties"]; ok {
		return ty.object(m, depth)
	}
	return "unknown"
}

func (ty *typer) name(t string, m map[string]any, depth int) string {
	switch t {
	case "string":
		return "string"
	case "number", "integer":
		return "number"
	case "boolean":
		return "boolean"
	case "null":
		return "null"
	case "array":
		if items, ok := m["items"]; ok {
			return "(" + ty.of(items, depth+1) + ")[]"
		}
		return "unknown[]"
	case "object":
		return ty.object(m, depth)
	}
	return "unknown"
}

func (ty *typer) object(m map[string]any, depth int) string {
	props, _ := m["properties"].(map[string]any)
	if len(props) == 0 || len(props) > maxDeclKeys {
		return looseArgsType
	}
	required := map[string]bool{}
	if list, ok := m["required"].([]any); ok {
		for _, r := range list {
			if s, ok := r.(string); ok {
				required[s] = true
			}
		}
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		if !declKey.MatchString(k) {
			return looseArgsType
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fields := make([]string, 0, len(keys))
	for _, k := range keys {
		opt := "?"
		if required[k] {
			opt = ""
		}
		fields = append(fields, quote(k)+opt+": "+ty.of(props[k], depth+1))
	}
	return "{ " + strings.Join(fields, "; ") + " }"
}

func literal(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		if !declLiteral.MatchString(x) {
			return "string", true
		}
		return quote(x), true
	case float64, bool:
		b, err := json.Marshal(x)
		return string(b), err == nil
	case nil:
		return "null", true
	}
	return "", false
}

func union(list []any, one func(any) (string, bool)) string {
	if len(list) == 0 || len(list) > maxDeclUnion {
		return "unknown"
	}
	parts := make([]string, 0, len(list))
	for _, x := range list {
		s, ok := one(x)
		if !ok {
			return "unknown"
		}
		if !slices.Contains(parts, s) {
			parts = append(parts, s)
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " | ") + ")"
}
