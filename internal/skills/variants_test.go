package skills_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/skills"
)

const variantDB = `import { defineDatabase, defineWidget, useRow, Face, Figure } from "popcan/widgets"

export const meta = { name: "Cups" }

export const db = defineDatabase([` + "`create table cups (id integer primary key)`" + `])

export default defineWidget({
  title: "Cups",
  sizes: ["s", "m"],
  render() {
    const n = useRow<{ n: number }>(db, "select count(*) n from cups")?.n ?? 0
    return <Face big={String(n)} label="Cups">PICTURE</Face>
  },
})
`

func variant(note, picture string) skills.VariantInput {
	src := strings.Replace(variantDB, "PICTURE", picture, 1)
	return skills.VariantInput{Note: note, Files: []skills.FileChange{{Path: "index.tsx", Content: &src}}}
}

var cupsFixture = json.RawMessage(`{"sql":["insert into cups (id) values (1)","insert into cups (id) values (2)","insert into cups (id) values (3)"]}`)

func TestVariantsAreDrawnFromTheFixtureAloneAndKeptApart(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	set, err := e.svc.ProposeVariants(ctx, agent, "cups", []skills.VariantInput{
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`),
	}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Variants) != 2 || set.Actor != skills.ActorOf(agent) {
		t.Fatalf("%+v", set)
	}
	for _, v := range set.Variants {
		if v.Error != "" || len(v.Widgets) != 1 || len(v.Widgets[0].Sizes) != 2 {
			t.Fatalf("%+v", v)
		}
		if f := v.Widgets[0].Sizes["s"].Face; f == nil || f.Big != "3" {
			t.Fatalf("the fixture's rows were not drawn: %+v", v.Widgets[0].Sizes["s"])
		}
	}
	if pic := set.Variants[1].Widgets[0].Sizes["m"].Face.Picture; pic == nil || pic.Figure != "bars" {
		t.Fatalf("%+v", pic)
	}
	if _, _, err := e.svc.Draft(agent, "cups"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a variant went into the draft: %v", err)
	}
	if _, err := e.svc.Get(ctx, "cups"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a variant reached main: %v", err)
	}
	if _, err := e.data.Query(ctx, agentdata.Owner{Kind: "skill", ID: "cups"}, "main", "select count(*) from cups", nil, agentdata.ModeRead); err == nil {
		t.Fatal("the fixture wrote the module's own database")
	}
	waiting, chosen, err := e.svc.Variants(agent, "cups")
	if err != nil || len(waiting) != 2 || chosen != nil || waiting[1].Note != "Bars" {
		t.Fatalf("%+v %+v %v", waiting, chosen, err)
	}
	sets, err := e.svc.VariantSets("cups")
	if err != nil || len(sets) != 1 || sets[0].Actor != skills.ActorOf(agent) || len(sets[0].Variants) != 2 {
		t.Fatalf("%+v %v", sets, err)
	}
	if kept := sets[0].Variants[1]; kept.Note != "Bars" || len(kept.Widgets) != 1 || kept.Widgets[0].Sizes["m"].Face.Picture.Figure != "bars" {
		t.Fatalf("the drawing was not kept: %+v", kept)
	}
}

func TestOnlyTheOwnerChoosesAndTheChoiceBecomesTheDraft(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.ProposeVariants(ctx, agent, "cups", []skills.VariantInput{
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`),
	}, cupsFixture); err != nil {
		t.Fatal(err)
	}
	actor := skills.ActorOf(agent)
	for _, c := range []skills.Caller{agent, builtin} {
		if _, err := e.svc.ChooseVariant(c, actor, "cups", 2); !errors.Is(err, skills.ErrOwnerChooses) {
			t.Fatalf("%s chose: %v", c.Kind, err)
		}
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2); err != nil {
		t.Fatal(err)
	}
	d, files, err := e.svc.Draft(agent, "cups")
	if err != nil || !strings.Contains(files["index.tsx"], `kind="bars"`) || !strings.Contains(d.Message, "Bars") {
		t.Fatalf("%+v %v", d, err)
	}
	waiting, chosen, err := e.svc.Variants(agent, "cups")
	if err != nil || len(waiting) != 0 || chosen == nil || chosen.N != 2 {
		t.Fatalf("%+v %+v %v", waiting, chosen, err)
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 1); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a deleted variant was chosen: %v", err)
	}
}

func TestABrokenVariantSaysWhyAndTheOthersAreDrawn(t *testing.T) {
	e := newEnv(t)
	set, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Broken", `<Figure kind="ring" label="Cups" value={missing} />`),
	}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	if set.Variants[0].Error != "" || set.Variants[1].Error == "" || len(set.Variants[1].Widgets) != 0 {
		t.Fatalf("%+v", set.Variants)
	}
}

func TestVariantsAreRefusedWhenTheyCannotBeAChoice(t *testing.T) {
	e := newEnv(t)
	ring := variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`)
	plain := "export const x = 1\n"
	cases := map[string][]skills.VariantInput{
		"one":          {ring},
		"four":         {ring, ring, ring, ring},
		"not a module": {ring, {Files: []skills.FileChange{{Path: "index.ts", Content: &plain}}}},
		"shared":       {ring, {Files: []skills.FileChange{{Path: "../../shared/x.ts", Content: &plain}}}},
	}
	for name, in := range cases {
		if _, err := e.svc.ProposeVariants(t.Context(), agent, "cups", in, nil); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{ring, ring}, json.RawMessage(`{"sql":[`+strings.Repeat(`"x",`, 60)+`"x"]}`)); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("a long fixture: %v", err)
	}
}

func TestProposingAgainReplacesTheVariants(t *testing.T) {
	e := newEnv(t)
	ring := variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`)
	bars := variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`)
	if _, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{ring, bars, ring}, cupsFixture); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{bars, ring}, cupsFixture); err != nil {
		t.Fatal(err)
	}
	waiting, _, err := e.svc.Variants(agent, "cups")
	if err != nil || len(waiting) != 2 || waiting[0].Note != "Bars" {
		t.Fatalf("%+v %v", waiting, err)
	}
	if other, _, _ := e.svc.Variants(builtin, "cups"); len(other) != 0 {
		t.Fatalf("another actor sees them: %+v", other)
	}
}
