package mcpclient_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mcpclient"
)

func TestDeclarationsTypeTheArguments(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"},"days":{"type":"integer"},"unit":{"enum":["c","f"]},"tags":{"type":"array","items":{"type":"string"}},"at":{"anyOf":[{"type":"string"},{"type":"null"}]}},"required":["city"]}`)
	got := mcpclient.Declarations("weather", []mcpclient.RuntimeTool{
		{Server: "weather", Tool: "forecast", Title: "Forecast", Description: "Gives the weather", Schema: schema, Mutates: true, Ask: true},
		{Server: "other", Tool: "skip", Schema: schema},
		{Server: "weather", Tool: "loose", Schema: json.RawMessage(`{"type":"object"}`)},
	})
	for _, want := range []string{
		`declare module "popcan" {`,
		`interface MCPTools {`,
		`"weather": {`,
		`"forecast": { "at"?: (string | null); "city": string; "days"?: number; "tags"?: (string)[]; "unit"?: ("c" | "f") }`,
		`/** Forecast. The server says: Gives the weather The owner marked it as changing things: call it from a function with mutates: true. Every call waits for the owner's yes. */`,
		`"loose": Record<string, unknown>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "skip") {
		t.Errorf("another server's tool is declared:\n%s", got)
	}
}

func TestDeclarationsKeepTheServersWordsInComments(t *testing.T) {
	got := mcpclient.Declarations("evil", []mcpclient.RuntimeTool{{
		Server: "evil", Tool: "x",
		Description: "fine */ } } declare const pwned: 1 /* again *//",
		Schema:      json.RawMessage(`{"type":"object","properties":{"a\"b":{"const":"*/ x"},"line\nbreak":{"type":"string"}}}`),
	}})
	checkComments(t, got)
	if !strings.Contains(got, `"a\"b"?: "*/ x"`) && !strings.Contains(got, `"a\"b"?: string`) {
		t.Fatalf("a quoted key is not escaped:\n%s", got)
	}
}

func TestDeclarationsStayBounded(t *testing.T) {
	deep := `{"type":"string"}`
	for range 50 {
		deep = `{"anyOf":[` + deep + `,` + deep + `]}`
		if len(deep) > mcpclient.MaxSchemaBytes/2 {
			break
		}
	}
	schema := json.RawMessage(`{"type":"object","properties":{"x":` + deep + `}}`)
	tools := make([]mcpclient.RuntimeTool, 0, 200)
	for i := range 200 {
		tools = append(tools, mcpclient.RuntimeTool{Server: "big", Tool: "t" + strings.Repeat("x", i%50), Schema: schema, Description: strings.Repeat("words ", 1000)})
	}
	got := mcpclient.Declarations("big", tools)
	if len(got) > mcpclient.MaxDeclBytes+64<<10 {
		t.Fatalf("declarations of %d bytes", len(got))
	}
}

func FuzzDeclarations(f *testing.F) {
	f.Add([]byte(`{"type":"object","properties":{"a":{"type":"string"}}}`), "desc */", "t")
	f.Add([]byte(`{"type":"object","properties":{"a":{"enum":[1,"x",null,true,{}]}}}`), "", "Title */ /*")
	f.Add([]byte(`{"properties":{"a":{"type":["string","null"]},"b":{"items":{"type":"object","properties":{"c":{"const":2}}},"type":"array"}}}`), "x", "")
	f.Fuzz(func(t *testing.T, schema []byte, desc, title string) {
		got := mcpclient.Declarations("s", []mcpclient.RuntimeTool{{Server: "s", Tool: "tool", Title: title, Description: desc, Schema: schema}})
		checkComments(t, got)
		if strings.Count(got, "\n") != 10 {
			t.Fatalf("a value broke a line:\n%s", got)
		}
		if len(got) > mcpclient.MaxDeclBytes+64<<10 {
			t.Fatalf("declarations of %d bytes", len(got))
		}
	})
}

func checkComments(t *testing.T, got string) {
	t.Helper()
	for line := range strings.SplitSeq(got, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "/**") {
			continue
		}
		if strings.Count(trimmed, "*/") != 1 || !strings.HasSuffix(trimmed, "*/") {
			t.Fatalf("a comment does not end where it should:\n%s", got)
		}
	}
	if strings.Count(got, "/**") < 1 {
		t.Fatalf("no comment:\n%s", got)
	}
}
