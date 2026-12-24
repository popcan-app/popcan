package skills

import (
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
	for _, want := range []string{"const db: { table, exec, query, batch, from }", `"popcan/widgets" exports:`, "function defineWidget<", "interface Meta { name, description, version, app, hosts, needs, repair, apps }", `"popcan/test" exports:`, "function test(name: string"} {
		if !strings.Contains(idx, want) {
			t.Errorf("index lacks %q", want)
		}
	}
	if len(idx) > len(Declarations)/3 {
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
