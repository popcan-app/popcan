package toolbox_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestExamplesAndGuidesAreReadByAnyReader(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx, c := t.Context(), toolbox.Caller{Kind: "token", ID: "tok_r", Can: scopes("skills.read")}
	res, err := e.box.Call(ctx, c, "examples_search", json.RawMessage(`{"query":"weather"}`))
	if err != nil {
		t.Fatal(err)
	}
	var found []struct{ ID, Kind string }
	if json.Unmarshal([]byte(res.Text), &found) != nil || len(found) == 0 || found[0].ID != "weather-now" {
		t.Fatalf("%s", res.Text)
	}
	res, err = e.box.Call(ctx, c, "examples_get", json.RawMessage(`{"id":"scan-docs"}`))
	if err != nil || !strings.Contains(res.Text, `"path":"index.tsx"`) || !strings.Contains(res.Text, "Capture") || strings.Contains(res.Text, `"path":"meta.json"`) {
		t.Fatalf("%v %s", err, res.Text)
	}
	if _, err := e.box.Call(ctx, c, "examples_get", json.RawMessage(`{"id":"nope"}`)); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(e.box.List(c), func(t toolbox.Tool) bool { return t.Name == "docs_get" }) {
		t.Fatal("the rules of agents name docs_get, so it is there from the start")
	}
	res, err = e.box.Call(ctx, c, "docs_get", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(res.Text, "style") || !strings.Contains(res.Text, "skills") {
		t.Fatalf("%v %s", err, res.Text)
	}
	if res, err = e.box.Call(ctx, c, "docs_get", json.RawMessage(`{"topic":"skills"}`)); err != nil || res.Text != skills.Guide {
		t.Fatal(err)
	}
	if res, err = e.box.Call(ctx, c, "docs_get", json.RawMessage(`{"topic":"style"}`)); err != nil || !strings.HasPrefix(res.Text, "# House style") {
		t.Fatal(err, res.Text)
	}
	if _, err := e.box.Call(ctx, c, "docs_get", json.RawMessage(`{"topic":"nope"}`)); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal(err)
	}
}

func variantArgs(t *testing.T) json.RawMessage {
	t.Helper()
	src := func(figure string) string {
		return `import { defineWidget, Face, Figure } from "popcan/widgets"

export const meta = { name: "Cups" }

export default defineWidget({
  title: "Cups",
  sizes: ["s", "m"],
  config: { n: 3 },
  render({ config }) {
    return <Face big={String(config.n)} label="Cups">` + figure + `</Face>
  },
})
`
	}
	b, err := json.Marshal(map[string]any{
		"module": "widgets/cups",
		"variants": []any{
			map[string]any{"note": "Ring", "files": []any{map[string]any{"path": "index.tsx", "content": src(`<Figure kind="ring" label="Cups" value={config.n} max={8} />`)}}},
			map[string]any{"note": "Bars", "files": []any{map[string]any{"path": "index.tsx", "content": src(`<Figure kind="bars" label="Cups" values={[1, config.n]} />`)}}},
		},
		"fixture": map[string]any{"config": map[string]any{"n": 5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVariantsAreShownAndOnlyTheOwnerChooses(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	agent := toolbox.Caller{Kind: "token", ID: "tok_a", Can: scopes("skills.read", "skills.draft")}
	res, err := e.box.Call(ctx, agent, toolbox.VariantsPropose, variantArgs(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.Card == nil || res.Card.Name != cards.Variants || !strings.Contains(res.Text, "Never pick one yourself") {
		t.Fatalf("%+v %s", res.Card, res.Text)
	}
	var data struct {
		Card struct {
			Slug, Actor string
			CanChoose   bool
			Variants    []struct {
				N       int
				Error   string
				Commit  string
				Widgets []struct {
					Sizes map[string]struct {
						Face struct{ Big string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(res.Card.Data, &data); err != nil {
		t.Fatal(err)
	}
	v := data.Card
	if v.Slug != "cups" || v.CanChoose || len(v.Variants) != 2 || v.Variants[1].Error != "" || v.Variants[1].Widgets[0].Sizes["m"].Face.Big != "5" {
		t.Fatalf("%+v", v)
	}
	if len(v.Variants[1].Commit) != 40 {
		t.Fatalf("the card does not name the variant it shows: %+v", v.Variants[1])
	}
	choose := json.RawMessage(`{"module":"cups","actor":"` + v.Actor + `","n":2,"commit":"` + v.Variants[1].Commit + `"}`)
	if _, err := e.box.Call(ctx, agent, "variants_choose", choose); !errors.Is(err, skills.ErrOwnerChooses) {
		t.Fatalf("the agent chose: %v", err)
	}
	stale := json.RawMessage(`{"module":"cups","actor":"` + v.Actor + `","n":2,"commit":"` + v.Variants[0].Commit + `"}`)
	if _, err := e.box.Call(ctx, owner, "variants_choose", stale); !errors.Is(err, skills.ErrVariantChanged) {
		t.Fatalf("a variant not shown was chosen: %v", err)
	}
	if _, err := e.box.Call(ctx, owner, "variants_choose", choose); err != nil {
		t.Fatal(err)
	}
	res, err = e.box.Call(ctx, agent, "variants_list", json.RawMessage(`{"module":"cups"}`))
	if err != nil || !strings.Contains(res.Text, `"waiting":[]`) || !strings.Contains(res.Text, `"note":"Bars"`) {
		t.Fatalf("%v %s", err, res.Text)
	}
	if _, files, err := e.sk.Draft(skills.Caller{Kind: "token", ID: "tok_a"}, "cups"); err != nil || !strings.Contains(files["index.tsx"], `kind="bars"`) {
		t.Fatalf("the choice is not the draft: %v", err)
	}
}

func TestVariantsAreNeverOfferedToLiteCallersOrClients(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	all := scopes("skills.read", "skills.draft", "skills.write", "skills.run")
	lite := toolbox.Caller{Kind: "token", ID: "tok_l", Lite: true, Can: all}
	client := toolbox.Caller{Kind: "agent", ID: "builtin", Client: "cl_1", Can: all}
	for _, c := range []toolbox.Caller{lite, client} {
		for _, name := range []string{toolbox.VariantsPropose, "variants_choose", "variants_list"} {
			if _, err := e.box.Call(t.Context(), c, name, variantArgs(t)); err == nil {
				t.Errorf("%s called %s", c.Kind, name)
			}
		}
	}
	tool, ok := e.box.Find("variants_choose")
	if !ok || tool.Group != toolbox.GroupCard || !tool.NoClients {
		t.Fatalf("%+v", tool)
	}
}

func TestModuleHistoryAndDiff(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	one := `import { defineWidget, Face } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => <Face big="1" label="One" /> })
`
	for _, src := range []string{one, strings.Replace(one, `"One"`, `"Two"`, 1)} {
		if _, err := e.sk.Save(ctx, "counter", scripthost.Files{"index.tsx": src}, "Change", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	c := toolbox.Caller{Kind: "token", ID: "tok_r", Can: scopes("skills.read")}
	res, err := e.box.Call(ctx, c, "module_history", json.RawMessage(`{"module":"widgets/counter"}`))
	if err != nil {
		t.Fatal(err)
	}
	var hist []struct {
		Hash  string
		Files []struct {
			Path           string
			Added, Removed int
		}
	}
	if json.Unmarshal([]byte(res.Text), &hist) != nil || len(hist) != 2 || len(hist[0].Files) != 1 || hist[0].Files[0].Added != 1 || hist[0].Files[0].Removed != 1 {
		t.Fatalf("%s", res.Text)
	}
	res, err = e.box.Call(ctx, c, "module_diff", json.RawMessage(`{"module":"counter","commit":"`+hist[0].Hash+`"}`))
	if err != nil || !strings.Contains(res.Text, `+export default defineWidget({ sizes: ["s"], render: () => <Face big="1" label="Two" /> })`) || res.Card == nil || res.Card.Name != cards.Diff {
		t.Fatalf("%v %s", err, res.Text)
	}
}
