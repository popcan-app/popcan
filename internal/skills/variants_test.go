package skills_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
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
	t.Parallel()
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
	t.Parallel()
	e := newEnv(t)
	set := proposeCups(t, e,
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`))
	actor := skills.ActorOf(agent)
	for _, c := range []skills.Caller{agent, builtin} {
		if _, err := e.svc.ChooseVariant(c, actor, "cups", 2, set.Variants[1].Commit); !errors.Is(err, skills.ErrOwnerChooses) {
			t.Fatalf("%s chose: %v", c.Kind, err)
		}
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2, set.Variants[1].Commit); err != nil {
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
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 1, set.Variants[0].Commit); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a deleted variant was chosen: %v", err)
	}
}

func TestABrokenVariantSaysWhyAndTheOthersAreDrawn(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func proposeCups(t *testing.T, e env, ins ...skills.VariantInput) skills.VariantSet {
	t.Helper()
	set, err := e.svc.ProposeVariants(t.Context(), agent, "cups", ins, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range set.Variants {
		if len(v.Commit) != 40 {
			t.Fatalf("variant %d carries no commit: %+v", v.N, v)
		}
	}
	return set
}

func TestAChoiceIsBoundToTheVariantTheOwnerSaw(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ring := variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`)
	bars := variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`)
	first := proposeCups(t, e, ring, bars)
	second := proposeCups(t, e, bars, ring)
	actor := skills.ActorOf(agent)
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2, first.Variants[1].Commit); !errors.Is(err, skills.ErrVariantChanged) {
		t.Fatalf("a stale card chose: %v", err)
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2, ""); err == nil {
		t.Fatal("a choice without the variant shown went through")
	}
	if _, _, err := e.svc.Draft(agent, "cups"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a refused choice made a draft: %v", err)
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2, second.Variants[1].Commit); err != nil {
		t.Fatal(err)
	}
	if _, files, err := e.svc.Draft(agent, "cups"); err != nil || !strings.Contains(files["index.tsx"], `kind="ring"`) {
		t.Fatalf("%v", err)
	}
	sets, err := e.svc.VariantSets("cups")
	if err != nil || len(sets) != 0 {
		t.Fatalf("%+v %v", sets, err)
	}
}

func TestAChoiceNeverDropsDraftWorkMadeAfterTheProposal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	set := proposeCups(t, e,
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`))
	later := strings.Replace(variantDB, "PICTURE", `<Figure kind="ring" label="Cups" value={n} max={12} />`, 1)
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "cups", []skills.FileChange{{Path: "index.tsx", Content: &later}}, false, "Later work"); err != nil {
		t.Fatal(err)
	}
	actor := skills.ActorOf(agent)
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 1, set.Variants[0].Commit); !errors.Is(err, skills.ErrVariantChanged) {
		t.Fatalf("the choice overwrote newer draft work: %v", err)
	}
	if _, files, err := e.svc.Draft(agent, "cups"); err != nil || !strings.Contains(files["index.tsx"], "max={12}") {
		t.Fatalf("the draft lost its work: %v", err)
	}
	again, err := e.svc.ProposeVariants(ctx, agent, "cups", []skills.VariantInput{
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`),
	}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ChooseVariant(owner, actor, "cups", 2, again.Variants[1].Commit); err != nil {
		t.Fatalf("a choice on an unchanged draft: %v", err)
	}
}

func TestProposingAgainKeepsTheRecordOfTheLastChoice(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ring := variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`)
	bars := variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`)
	set := proposeCups(t, e, ring, bars)
	if _, err := e.svc.ChooseVariant(owner, skills.ActorOf(agent), "cups", 2, set.Variants[1].Commit); err != nil {
		t.Fatal(err)
	}
	proposeCups(t, e, bars, ring)
	waiting, chosen, err := e.svc.Variants(agent, "cups")
	if err != nil || len(waiting) != 2 || chosen == nil || chosen.N != 2 || chosen.Note != "Bars" {
		t.Fatalf("%+v %+v %v", waiting, chosen, err)
	}
}

const pageVariant = `import { defineDatabase, defineWidget, definePage, useRow, useRows, Face, Heading, Grid } from "popcan/widgets"

export const meta = { name: "Cups" }

export const db = defineDatabase([` + "`create table cups (id integer primary key)`" + `])

export const all = definePage({
  name: "all",
  title: "All cups",
  params: { order: ["new", "old"] },
  render({ params }) {
    const rows = useRows<{ id: number }>(db, "select id from cups order by id " + (params.order === "old" ? "asc" : "desc"))
    return (
      <>
        <Heading>HEADING</Heading>
        <Grid items={rows.map((r) => ({ id: String(r.id), title: "Cup " + r.id }))} empty="None" />
      </>
    )
  },
})
`

func TestVariantsOfPagesAreDrawn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	page := func(note, heading string) skills.VariantInput {
		src := strings.Replace(pageVariant, "HEADING", heading, 1)
		return skills.VariantInput{Note: note, Files: []skills.FileChange{{Path: "index.tsx", Content: &src}}}
	}
	fx := json.RawMessage(`{"sql":["insert into cups (id) values (1)","insert into cups (id) values (2)"],"params":{"all":{"order":"old"}}}`)
	set, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{page("Plain", "Cups"), page("Loud", "ALL THE CUPS")}, fx)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Cups", "ALL THE CUPS"} {
		v := set.Variants[i]
		if v.Error != "" || len(v.Pages) != 1 || v.Pages[0].Name != "all" || v.Pages[0].Title != "All cups" {
			t.Fatalf("%+v", v)
		}
		raw, _ := json.Marshal(v.Pages[0].Page)
		if !strings.Contains(string(raw), want) || !strings.Contains(string(raw), `"Cup 1"`) || strings.Index(string(raw), `"Cup 1"`) > strings.Index(string(raw), `"Cup 2"`) {
			t.Fatalf("the page was not drawn from the fixture: %s", raw)
		}
	}
	sets, err := e.svc.VariantSets("cups")
	if err != nil || len(sets) != 1 || len(sets[0].Variants[1].Pages) != 1 {
		t.Fatalf("%+v %v", sets, err)
	}
	if _, err := e.svc.ChooseVariant(owner, skills.ActorOf(agent), "cups", 1, set.Variants[0].Commit); err != nil {
		t.Fatal(err)
	}
}

func TestAFixtureStaysInItsScratchDatabase(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	dir := t.TempDir()
	files := scripthost.Files{"index.tsx": strings.Replace(variantDB, "PICTURE", "", 1)}
	for name, q := range map[string]string{
		"attach": "ATTACH '" + dir + "/x.db' AS x",
		"vacuum": "VACUUM INTO '" + dir + "/y.db'",
		"pragma": "PRAGMA writable_schema = 1",
	} {
		fx, err := skills.ParseFixture(json.RawMessage(`{"sql":[` + strconv.Quote(q) + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.DrawFixture(t.Context(), "cups", files, fx); err == nil {
			t.Errorf("%s ran", name)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("a fixture wrote outside its database: %v", left)
	}
}

func TestAFixtureThatRunsAwayIsCut(t *testing.T) {
	e := newEnv(t)
	skills.SetFixtureTime(t, 300*time.Millisecond)
	files := scripthost.Files{"index.tsx": strings.Replace(variantDB, "PICTURE", "", 1)}
	fx, err := skills.ParseFixture(json.RawMessage(`{"sql":["with recursive r(x) as (select 1 union all select x + 1 from r) select count(*) from r"]}`))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := e.svc.DrawFixture(t.Context(), "cups", files, fx); err == nil {
		t.Fatal("it ran")
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("the fixture ran for %s", took)
	}
}

func TestAVariantThatReachesOutGetsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	for name, c := range map[string]struct {
		body  string
		drawn bool
	}{
		"http":  {`http.fetch("` + srv.URL + `/")`, false},
		"fetch": {`void fetch("` + srv.URL + `/").then(() => db.exec("insert into cups (id) values (8)"))`, true},
		"write": {`db.exec("insert into cups (id) values (9)")`, false},
	} {
		src := strings.Replace(variantDB, `from "popcan/widgets"`, `from "popcan/widgets"`+"\nimport { http } from \"popcan\"", 1)
		src = strings.Replace(src, "    const n =", "    "+c.body+"\n    const n =", 1)
		src = strings.Replace(src, "PICTURE", "", 1)
		d, err := e.svc.DrawFixture(t.Context(), "cups", scripthost.Files{"index.tsx": src}, skills.Fixture{})
		if (err == nil) != c.drawn {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil && d.Widgets[0].Sizes["s"].Face.Big != "0" {
			t.Errorf("%s: %+v", name, d.Widgets[0].Sizes["s"].Face)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("a view reached the network %d times", n)
	}
}

func TestTheFixtureClockFollowsTheOwnersZone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	tokyo := time.FixedZone("Tokyo", 9*3600)
	e.svc.SetLocation(func(context.Context) *time.Location { return tokyo })
	src := `import { defineWidget, useClock, Face } from "popcan/widgets"

export default defineWidget({
  title: "Hour",
  sizes: ["s"],
  dependsOn: { clock: "1m" },
  render() {
    return <Face big={String(useClock().hour)} label="Hour" />
  },
})
`
	drawn, err := e.svc.DrawFixture(t.Context(), "hour", scripthost.Files{"index.tsx": src}, skills.Fixture{})
	if err != nil {
		t.Fatal(err)
	}
	if f := drawn.Widgets[0].Sizes["s"].Face; f == nil || f.Big != "18" {
		t.Fatalf("the clock is not the owner's: %+v", drawn.Widgets[0].Sizes["s"])
	}
}

func TestAFixtureDrawingHidesSecrets(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, func(d *skills.Deps) {
		d.Hide = func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("hunter2"), []byte("[hidden]")) }
	})
	fx, err := skills.ParseFixture(json.RawMessage(`{"config":{"word":"hunter2"}}`))
	if err != nil {
		t.Fatal(err)
	}
	src := `import { defineWidget, Face } from "popcan/widgets"

export default defineWidget({
  title: "Word",
  sizes: ["s"],
  config: { word: "" },
  render({ config }) {
    return <Face big={config.word} label="Word" />
  },
})
`
	drawn, err := e.svc.DrawFixture(t.Context(), "word", scripthost.Files{"index.tsx": src}, fx)
	if err != nil {
		t.Fatal(err)
	}
	if f := drawn.Widgets[0].Sizes["s"].Face; f == nil || f.Big != "[hidden]" {
		t.Fatalf("%+v", drawn.Widgets[0].Sizes["s"])
	}
}

func TestADrawingTooLargeToKeepIsNoChoice(t *testing.T) {
	e := newEnv(t)
	skills.SetMaxDrawn(t, 400)
	set, err := e.svc.ProposeVariants(t.Context(), agent, "cups", []skills.VariantInput{
		variant("Ring", `<Figure kind="ring" label="Cups" value={n} max={8} />`),
		variant("Bars", `<Figure kind="bars" label="Cups" values={[1, n]} />`),
	}, cupsFixture)
	if err != nil {
		t.Fatal(err)
	}
	sets, err := e.svc.VariantSets("cups")
	if err != nil || len(sets) != 1 {
		t.Fatalf("%+v %v", sets, err)
	}
	for i, v := range set.Variants {
		if v.Error == "" || len(v.Widgets) != 0 || sets[0].Variants[i].Error != v.Error {
			t.Fatalf("the card and Skills disagree: %+v %+v", v, sets[0].Variants[i])
		}
	}
}
