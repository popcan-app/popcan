package toolbox

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

var toolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}$`)

func TestFunctionNames(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("com-example-", 4) + "shop"
	for ref, want := range map[string]string{
		"greeter#hello":          "greeter__hello",
		"com-shop-example#_peek": "com-shop-example___peek",
		long + "#offers":         "",
		long + "#offers2":        "",
	} {
		got := functionTool(ref, nameHash)
		if want != "" && got != want || !toolName.MatchString(got) || got != functionTool(ref, nameHash) {
			t.Errorf("%s: %s", ref, got)
		}
	}
	if functionTool(long+"#offers", nameHash) == functionTool(long+"x#offers", nameHash) {
		t.Error("two long names met")
	}
}

func TestNamesThatMeetAreToldApartTheSameWay(t *testing.T) {
	t.Parallel()
	same := func(ref string, hash int) string {
		if hash == nameHash {
			return "x__same"
		}
		return functionTool(ref, hash)
	}
	a := functionNames([]string{"b#f", "a#f", "c#f"}, same)
	b := functionNames([]string{"c#f", "b#f", "a#f"}, same)
	if len(a) != 3 || a["x__same"] != "a#f" {
		t.Fatalf("%v", a)
	}
	for name, ref := range a {
		if b[name] != ref {
			t.Fatalf("the order of the skills changed a name: %v %v", a, b)
		}
	}
}

func FuzzFunctionTool(f *testing.F) {
	f.Add("com-example-shop", "pay", "com-example-sho", "ppay")
	f.Add(strings.Repeat("a", 64), strings.Repeat("_", 64), strings.Repeat("a", 64), strings.Repeat("_", 63))
	slug, fn := regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`), regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	f.Fuzz(func(t *testing.T, s1, f1, s2, f2 string) {
		if !slug.MatchString(s1) || !slug.MatchString(s2) || !fn.MatchString(f1) || !fn.MatchString(f2) {
			t.Skip()
		}
		a, b := functionTool(s1+"#"+f1, nameHash), functionTool(s2+"#"+f2, nameHash)
		if !toolName.MatchString(a) || !strings.Contains(a, functionSep) {
			t.Fatal(a)
		}
		if (a == b) != (s1 == s2 && f1 == f2) {
			t.Fatalf("%s#%s and %s#%s are both %s", s1, f1, s2, f2, a)
		}
	})
}

func FuzzFunctionSchema(f *testing.F) {
	for _, s := range []string{
		``, `null`, `{}`, `[]`, "{\"type\":\"object\",\"properties\":{\"a\":{\"type\":\"string\",\"description\":\"x\u202ey\"}},\"required\":[\"a\",\"a\"]}",
		`{"type":"array","items":{"type":"string"}}`, `{"type":["object","null"]}`, `{"anyOf":[{"type":"object"},null]}`,
		`{"type":"object","properties":{"bad name":{"type":"nope"}}}`, `{"type":"object","properties":{"a":null},"additionalProperties":5}`,
		`{"type":"object","additionalProperties":{"type":"nope"}}`, `{"enum":[{}]}`, `{"type":7}`, `{"type":"object","properties":{"a":{"minLength":-1}}}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		out, wrapped := functionSchema(json.RawMessage(raw))
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil || m["type"] != "object" {
			t.Fatalf("%s: %v", out, err)
		}
		props, ok := m["properties"].(map[string]any)
		if !ok || m["anyOf"] != nil || m["enum"] != nil {
			t.Fatalf("%s", out)
		}
		for name := range props {
			if !argName.MatchString(name) {
				t.Fatalf("%q", name)
			}
		}
		if _, has := props["params"]; wrapped && (!has || len(props) != 1) {
			t.Fatalf("%s", out)
		}
		if len(out) > maxFunctionBytes+200 {
			t.Fatal(len(out))
		}
		if _, err := scripthost.ParseSchema(out); err != nil {
			t.Fatal(err)
		}
	})
}
