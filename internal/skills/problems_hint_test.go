package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestHintImports(t *testing.T) {
	t.Parallel()
	ps := hintImports([]scripthost.Problem{
		{Message: "TS2307: Cannot find module '@popcan/skill' or its corresponding type declarations."},
		{Message: "TS2307: Cannot find module './lib/b' or its corresponding type declarations."},
		{Message: "TS2322: Type 'string' is not assignable to type 'number'."},
	})
	if m := ps[0].Message; !strings.Contains(m, `the SDK module is "popcan"`) || !strings.Contains(m, "skills_types") || len(m) > scripthost.MaxProblemMessage {
		t.Fatalf("npm import: %q", m)
	}
	for _, p := range ps[1:] {
		if strings.Contains(p.Message, "SDK") {
			t.Fatalf("hinted %q", p.Message)
		}
	}
}

func TestHintMissingMembers(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"SkillMeta": "the type of meta is Meta",
		"clock":     "Date.now()",
		"test":      `test and expect come from "popcan/test"`,
	}
	for name, want := range cases {
		ps := hintImports([]scripthost.Problem{{Message: "TS2305: Module '\"popcan\"' has no exported member '" + name + "'."}})
		if m := ps[0].Message; !strings.Contains(m, want) || !strings.Contains(m, "popcan exports fn, s, log") || !strings.Contains(m, "traffic") || len(m) > scripthost.MaxProblemMessage {
			t.Errorf("%s: %q (%d bytes)", name, m, len(m))
		}
	}
}

func TestTypesIndexAndSelection(t *testing.T) {
	t.Parallel()
	idx := TypesIndex()
	for _, want := range []string{"const db: { table, exec, query, batch, from }", `"popcan/widgets":`, "function defineWidget<", "types: FnSpec, Meta", "tags: Text, Heading", `"popcan/test":`, "function test(name: string"} {
		if !strings.Contains(idx, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if len(idx) > len(Declarations)/8 {
		t.Fatalf("the index is %d bytes of %d", len(idx), len(Declarations))
	}
	text, unknown := TypesFor([]string{"db", "popcan/test", "SkillMeta"})
	for _, want := range []string{"export const db: {", "export interface Table<R> {", "export type Where<R>", "type OrderBy<R>", `declare module "popcan/test" {`, "toHaveLength"} {
		if !strings.Contains(text, want) {
			t.Errorf("selection lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "export const traffic") || len(unknown) != 1 || unknown[0] != "SkillMeta" {
		t.Fatalf("unknown %v", unknown)
	}
	n := 0
	for _, d := range declBlocks() {
		n += len(d.text)
	}
	if n < len(Declarations)*9/10 {
		t.Fatalf("the blocks cover %d of %d bytes", n, len(Declarations))
	}
}

func TestTheTypesComeInParts(t *testing.T) {
	t.Parallel()
	n, idx := 0, TypesIndex()
	for _, p := range typeParts() {
		text := p.text()
		if topicHelp[p.topic] == "" || !strings.Contains(idx, "## "+p.topic+": ") {
			t.Errorf("%s has no line in the index", p.topic)
		}
		if len(text) > 20<<10 {
			t.Errorf("%s is %d bytes; cut it in two", p.topic, len(text))
		}
		n += len(p.blocks)
		t.Log(p.topic, len(p.blocks), len(text))
	}
	if n != len(declBlocks()) {
		t.Errorf("%d of %d declarations are in a part", n, len(declBlocks()))
	}
	for _, d := range declBlocks() {
		if d.exported && !strings.Contains(idx, d.name) {
			t.Errorf("the index lacks %s", d.name)
		}
	}
	for _, x := range typeTopics {
		if !slices.ContainsFunc(declBlocks(), func(d declBlock) bool { return d.module+"#"+d.name == x.from }) {
			t.Errorf("no declaration %s", x.from)
		}
	}
	if text, unknown := TypesFor([]string{"tasks"}); len(unknown) > 0 || !strings.Contains(text, "lastSnapshots") || !strings.Contains(text, "handoff") {
		t.Error(unknown, text)
	}
	if text, _ := TypesFor([]string{"test", "signin"}); !strings.Contains(text, "const expect") && !strings.Contains(text, "function expect") || !strings.Contains(text, "CodeQuery") {
		t.Error("a topic named like an export is only that export", text)
	}
	if text := typeFiles()["traffic.md"]; !strings.Contains(text, "export const traffic") || strings.Contains(text, "export const wallet") {
		t.Error(text)
	}
}
