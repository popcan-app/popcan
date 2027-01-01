package check

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

var update = flag.Bool("update", false, "write testdata")

const (
	parcels    = "parcels"
	parcelsDir = "workflows/parcels/"
	entry      = parcelsDir + "index.ts"
	testOf     = parcelsDir + "parse.test.ts"
	takeOf     = "takes/parcels/list.json"

	header = `format: 1
version: 1
name: Parcels
text: Lists the parcels that are on their way.
authors:
  - { github: ada-example, name: Ada Example }
popcan: 0.1.0
`
	indexTS = `import { defineDatabase, fn, http, s, type Meta } from "popcan"
import { open } from "./parse"

const data = defineDatabase({
  migrations: ["create table parcels (id text primary key)"],
  tables: { parcels: { columns: { id: "text" }, key: "id" } },
})

export const meta: Meta = {
  name: "Parcels",
  description: "An invented example",
  hosts: ["api.parcels.example"],
  needs: ["net", "db"],
}

export const list = fn(
  { why: "Lists the parcels on their way", needs: ["net", "db"], mutates: true, returns: s.array(s.string()) },
  () => {
    const res = http.fetch("https://api.parcels.example/v1/parcels")
    const ids = open(JSON.parse(res.body))
    for (const id of ids) data.tables.parcels.upsert({ id })
    return ids
  },
)

export const count = fn({ why: "Counts what is kept", needs: ["db"], returns: s.number() }, () => data.tables.parcels.count())
`
	parseTS = `export interface Parcel {
  id: string
  state: string
}

export const open = (list: Parcel[]) => list.filter((p) => p.state === "on its way").map((p) => p.id)
`
	parseTest = `import { expect, test } from "popcan/test"
import { count } from "./index"
import { open } from "./parse"

test("leaves out what arrived", () => {
  expect(open([{ id: "a", state: "arrived" }])).toEqual([])
})

test("counts nothing at first", async () => {
  expect(await count({})).toBe(0)
})
`
	takeJSON = `{
  "format": 1,
  "ref": "parcels#list",
  "on": "2026-12-30",
  "params": {},
  "calls": [
    {
      "kind": "call",
      "name": "http.fetch",
      "args": ["https://api.parcels.example/v1/parcels"],
      "result": { "status": 200, "headers": {}, "encoding": "text", "body": "[{\"id\":\"VK 73\",\"state\":\"on its way\"}]" }
    }
  ],
  "returns": ["VK 73"]
}
`
)

type files = map[string][]byte

func good() files {
	return files{
		packfile.File: []byte(header), entry: []byte(indexTS), parcelsDir + "parse.ts": []byte(parseTS),
		testOf: []byte(parseTest), takeOf: []byte(takeJSON),
	}
}

// made gives a pack its README, unless it has one.
func made(f files) files {
	if _, ok := f[packfile.ReadmeFile]; !ok {
		h, _ := packfile.Parse(parcels, f[packfile.File])
		f[packfile.ReadmeFile] = packfile.Readme(h, f, nil)
	}
	return f
}

func edit(f files, at, from, to string) files {
	if !strings.Contains(string(f[at]), from) {
		panic(at + " has no " + from)
	}
	f[at] = []byte(strings.Replace(string(f[at]), from, to, 1))
	return f
}

type bad struct {
	pack files
	main map[string]files
	// runs says that only a check that runs the code finds it.
	runs bool
}

// badPacks has one pack for each refusal of this package. The part of the name before a dot is its code.
func badPacks() map[string]bad {
	next := func(f files) files {
		return edit(edit(f, packfile.File, "version: 1", "version: 2"), packfile.File, "authors:", "news: Something is new.\nauthors:")
	}
	out := map[string]bad{
		"secret":               {pack: edit(good(), entry, "const data", "const apiKey = \"q8ZrT2vLx0Wn5KyB7dHs3JfM\"\n\nconst data")},
		"private.mail":         {pack: edit(good(), packfile.File, "that are on their way", "of ada@parcels-by-ada.dev")},
		"private.card":         {pack: edit(good(), takeOf, "VK 73", "4539 1488 0343 6467")},
		"private.account":      {pack: edit(good(), testOf, `id: "a"`, `id: "DE44 5001 0517 5407 3249 31"`)},
		"wide-hosts":           {pack: edit(good(), entry, `"api.parcels.example"]`, `"api.parcels.example", "*.co.uk"]`)},
		"fetched-code.import":  {pack: edit(good(), entry, "const data", "const more = await import(\"https://code.example/a.js\")\n\nconst data")},
		"fetched-code.eval":    {pack: edit(good(), entry, "const data", "const more = eval(\"1\")\n\nconst data")},
		"fetched-code.script":  {pack: edit(good(), entry, "const data", "const more = `<script src=\"x\">`\n\nconst data")},
		"fetched-code.builder": {pack: edit(good(), entry, "const data", "const more = new Function(\"return 1\")\n\nconst data")},
		"minified":             {pack: edit(good(), entry, "const data", "const n=0"+strings.Repeat(";{let a=1,b=a+n}", 80)+"\n\nconst data")},
		"bad-take.call":        {pack: edit(good(), takeOf, `"kind": "call"`, `"kind": "guess"`)},
		"bad-take.function":    {pack: edit(good(), entry, "export const list", "const list"), runs: true},
		"take-fails":           {pack: edit(good(), parcelsDir+"parse.ts", "on its way", "on the way"), runs: true},
		"take-fails.call":      {pack: edit(good(), entry, "/v1/parcels", "/v2/parcels"), runs: true},
		"code":                 {pack: edit(good(), entry, "from \"./parse\"", "from \"./parsed\""), runs: true},
		"test-fails":           {pack: edit(good(), testOf, "toBe(0)", "toBe(1)"), runs: true},
		"untested.take":        {pack: func() files { f := good(); delete(f, takeOf); return f }(), runs: true},
		"untested.scene":       {pack: func() files { f := good(); delete(f, testOf); return f }(), runs: true},
		"setup":                {pack: edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\nsetup:\n  ready: parcels#list"), runs: true},
		"setup.home":           {pack: edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\nsetup:\n  home: [parcels#count]"), runs: true},
		"migration":            {pack: next(edit(good(), entry, "id text primary key", "id text primary key, shop text")), main: map[string]files{parcels: good()}, runs: true},
	}
	out["old-readme"] = bad{pack: edit(made(good()), packfile.File, "name: Parcels", "name: Parcels now")}
	out["old-readme.edited"] = bad{pack: edit(made(good()), packfile.ReadmeFile, "Version 1.", "Version 1. More of it.")}
	out["unknown-pack"] = bad{pack: edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\ngoes_with:\n  letters: Reads the letters.")}
	out["unknown-pack.similar"] = bad{pack: edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\nsimilar:\n  letters: Parcels reads the shop; Letters reads the mail.")}
	out["unknown-pack.itself"] = bad{pack: edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\nsimilar:\n  "+parcels+": Parcels is Parcels.")}
	for _, b := range out {
		made(b.pack)
		for _, f := range b.main {
			made(f)
		}
	}
	return out
}

func writeFiles(t *testing.T, dir string, f files) {
	t.Helper()
	for at, b := range f {
		file := filepath.Join(dir, filepath.FromSlash(at))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFiles(t *testing.T, dir string) files {
	t.Helper()
	out := files{}
	if err := filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(at)
		rel, _ := filepath.Rel(dir, at)
		out[filepath.ToSlash(rel)] = b
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func read(t *testing.T, f files) packfile.Pack {
	t.Helper()
	p, problems := packfile.Read(parcels, f, true)
	if len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
	return p
}

func service(t *testing.T) *skills.Service {
	t.Helper()
	return skills.New(nil, nil, runnertest.New(t), skills.Deps{Scratch: t.TempDir()}, time.Now)
}

func checked(t *testing.T, s Skills, before *packfile.Pack, p packfile.Pack, others ...packfile.Header) Report {
	t.Helper()
	rep, err := Pack(t.Context(), s, before, p, others)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestAGoodPackPasses(t *testing.T) {
	t.Parallel()
	for _, s := range []Skills{nil, service(t)} {
		if rep := checked(t, s, nil, read(t, readFiles(t, filepath.Join("testdata", "good", packfile.Folder, parcels)))); len(rep.Problems) > 0 || rep.Pack != parcels {
			t.Errorf("%+v", rep)
		}
	}
}

func TestTheExampleOfTheFormPassesWithItsCode(t *testing.T) {
	t.Parallel()
	const example = "com-greenleaf-example"
	f := readFiles(t, filepath.Join("..", "packfile", "testdata", "example", packfile.Folder, example))
	p, problems := packfile.Read(example, f, true)
	if len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
	if rep := checked(t, service(t), nil, p); len(rep.Problems) > 0 {
		t.Errorf("%+v", rep.Problems)
	}
}

func TestEveryBadPackIsRefusedForItsReason(t *testing.T) {
	t.Parallel()
	all := badPacks()
	folder := func(name string) string {
		if all[name].runs {
			return filepath.Join("testdata", "bad-run", name)
		}
		return filepath.Join("testdata", "bad", name)
	}
	if *update {
		for _, set := range []string{"bad", "bad-run"} {
			if err := os.RemoveAll(filepath.Join("testdata", set)); err != nil {
				t.Fatal(err)
			}
		}
		writeFiles(t, filepath.Join("testdata", "good", packfile.Folder, parcels), made(good()))
		for name, b := range all {
			writeFiles(t, filepath.Join(folder(name), packfile.Folder, parcels), b.pack)
			for id, f := range b.main {
				writeFiles(t, filepath.Join(folder(name), "main", packfile.Folder, id), f)
			}
		}
	}
	list, err := filepath.Glob(filepath.Join("testdata", "bad*", "*", packfile.Folder))
	if err != nil || len(list) != len(all) {
		t.Fatalf("%d folders for %d refusals: go test ./internal/packs/check -run Bad -update (%v)", len(list), len(all), err)
	}
	var said strings.Builder
	s := service(t)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		p := read(t, readFiles(t, filepath.Join(folder(name), packfile.Folder, parcels)))
		var before *packfile.Pack
		if main := filepath.Join(folder(name), "main", packfile.Folder, parcels); all[name].main != nil {
			b := read(t, readFiles(t, main))
			before = &b
		}
		code, _, _ := strings.Cut(name, ".")
		found := func(r Report) bool {
			return slices.ContainsFunc(r.Problems, func(p packfile.Problem) bool { return p.Code == code })
		}
		static := checked(t, nil, before, p)
		static.Problems = append(static.Problems, Community(p, nil)...)
		if got := found(static); got == all[name].runs {
			t.Errorf("%s: found without running it: %t", name, got)
		}
		rep := checked(t, s, before, p)
		rep.Problems = append(rep.Problems, Community(p, nil)...)
		if !found(rep) {
			t.Errorf("%s: %+v", name, rep.Problems)
		}
		fmt.Fprintf(&said, "%s\n", name)
		for _, p := range rep.Problems {
			fmt.Fprintf(&said, "  %s:%d %s: %s\n", p.File, p.Line, p.Code, p.Text)
		}
	}
	golden := filepath.Join("testdata", "bad.txt")
	if *update {
		if err := os.WriteFile(golden, []byte(said.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(golden); err != nil || string(want) != said.String() {
		t.Errorf("the problems are others than in %s:\n%s", golden, said.String())
	}
}

// can answers what the code can do, which is worked out elsewhere.
type can struct {
	Skills
	of func(files map[string]string) (skills.Can, error)
}

func (c can) Can(_ context.Context, files map[string]string) (skills.Can, []skills.CodeProblem, error) {
	v, err := c.of(files)
	return v, nil, err
}

func TestWhatAPersonLooksAt(t *testing.T) {
	t.Parallel()
	before := read(t, good())
	f := edit(edit(good(), packfile.File, "version: 1", "version: 2"), packfile.File, "authors:\n  - { github: ada-example, name: Ada Example }", "news: It opens the app.\nauthors:\n  - { github: bob-example }")
	f["README.md"] = []byte("# Parcels\n\nCall +44 20 7946 0958.\n")
	f = edit(f, takeOf, `"returns": ["VK 73"]`, `"stoppedBefore": "http.fetch"`)
	f = edit(edit(f, entry, `"net", "db"], mutates`, `"net", "db", "web"], mutates`), entry, `needs: ["net", "db"],`, `needs: ["net", "db", "web"],`)
	f = edit(f, entry, "const data", "export const button = { text: \"Pay now\", why: \"Order\" }\n\nconst data")
	s := can{service(t), func(files map[string]string) (skills.Can, error) {
		v := skills.Can{Hash: "h", Lines: []skills.CanLine{{Kind: "host", What: "api.parcels.example"}}}
		if strings.Contains(files["workflows/parcels/index.ts"], "Pay now") {
			v.Lines = append(v.Lines, skills.CanLine{Kind: "host", What: "b.example"}, skills.CanLine{Kind: "pair", What: "codes", To: "b.example"})
		}
		return v, nil
	}}
	rep := checked(t, s, &before, read(t, f), before.Header, packfile.Header{ID: "parcel", Name: "One Parcel"})
	all := strings.Join(rep.Look, "\n")
	for _, want := range []string{
		"New author: bob-example.", "No author any more: ada-example.", "README.md:3: +44 20 7946 0958 looks like a phone number.", "the last step was never tried. The run stopped before http.fetch",
		`looks for "Pay now" on the screen`, "say nothing of paying, sending or deleting: list.", "New host: b.example.", "It reads codes and can send to b.example.", "close to the pack parcel (One Parcel)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is not in\n%s", want, all)
		}
	}
	if strings.Contains(all, `"Order"`) || rep.Before == nil || len(rep.Before.Lines) != 1 || !rep.Can.Lines[1].New || rep.Can.Lines[0].New {
		t.Errorf("%s\n%+v %+v", all, rep.Can, rep.Before)
	}
}

type away struct{ Skills }

func (away) CheckProblems(context.Context, scripthost.Files) (skills.Meta, []scripthost.FnSpec, []skills.CodeProblem, error) {
	return skills.Meta{}, nil, nil, scripthost.ErrUnavailable
}

func TestAnEngineThatIsAwaySaysNothingAboutThePack(t *testing.T) {
	t.Parallel()
	if _, err := Pack(t.Context(), away{}, nil, read(t, good()), nil); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestATestThatTestsNothing(t *testing.T) {
	t.Parallel()
	s := service(t)
	head := "import { fn, http } from \"popcan\"\n\nexport const meta = { name: \"Parcels\", description: \"x\", hosts: [\"api.parcels.example\"], needs: [\"net\"] }\n\n"
	calls := `() => {
  http.fetch("https://api.parcels.example/other", { method: "POST", body: "x" })
  throw new Error("this never worked")
}`
	empty := `{"format":1,"ref":"parcels#list","on":"2026-12-30","params":{},"calls":[],"stoppedBefore":"http.fetch"}`
	for name, c := range map[string]struct{ options, code, take, test, refused, look string }{
		"no call before the stop":  {`mutates: true`, calls, empty, "", codeTake, ""},
		"another stop":             {`mutates: true`, calls, strings.Replace(empty, "http.fetch", "devices.act", 1), "", codeTakeFails, ""},
		"a constant":               {`mutates: false`, `() => ["VK 73"]`, takeJSON, "", codeTakeFails, ""},
		"a file without a test":    {`mutates: false, needs: []`, `() => { throw new Error("this never worked") }`, "", "import { list } from \"./index\"\n\nlist\n", codeUntested, ""},
		"a test that only imports": {`mutates: false, needs: []`, `() => { throw new Error("this never worked") }`, "", "import { expect, test } from \"popcan/test\"\nimport { list } from \"./index\"\n\ntest(\"x\", () => expect(1).toBe(1))\nvoid list\n", codeUntested, ""},
		"an empty list":            {`mutates: false`, `() => JSON.parse(http.fetch("https://api.parcels.example/v1/parcels").body).filter((p: { id: string }) => p.id === "x")`, strings.Replace(takeJSON, `["VK 73"]`, `[]`, 1), "", "", "returns nothing"},
	} {
		needs := `needs: ["net"], `
		if strings.Contains(c.options, "needs") {
			needs = ""
		}
		f := files{packfile.File: []byte(header), entry: []byte(head + `export const list = fn({ why: "Lists", ` + needs + c.options + ` }, ` + c.code + ")\n")}
		if c.take != "" {
			f[takeOf] = []byte(c.take)
		}
		if c.test != "" {
			f[parcelsDir+"index.test.ts"] = []byte(c.test)
		}
		rep := checked(t, s, nil, read(t, f))
		if c.refused != "" && !slices.ContainsFunc(rep.Problems, func(p packfile.Problem) bool { return p.Code == c.refused }) || c.refused == "" && len(rep.Problems) > 0 || !strings.Contains(strings.Join(rep.Look, "\n"), c.look) {
			t.Errorf("%s: %+v %q", name, rep.Problems, rep.Look)
		}
	}
}

func TestWideHosts(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]bool{"*": true, "*.com": true, "*.co.uk": true, "*.github.io": true, "*.shop.example": false, "*.shop.co.uk": false, "api.shop.com": false, "com": false} {
		if skills.WideHost(host) != want {
			t.Errorf("%s: %t", host, !want)
		}
	}
}

func TestMakeTake(t *testing.T) {
	t.Parallel()
	s := service(t)
	src := scripthost.Files{"index.ts": `import { fn, http, s } from "popcan"
export const meta = { name: "A", hosts: ["a.example"], needs: ["net"] }
export const find = fn({ why: "Finds", needs: ["net"], returns: s.array(s.string()) }, () => {
  const rows = JSON.parse(http.fetch("https://a.example/").body)
  return rows.filter((r: any) => r.shop.length > 3 && r.shop.charCodeAt(0) === 90).map((r: any) => r.shop)
})
`}
	real := takes.Take{Ref: "a#find", On: "2026-12-05", Params: json.RawMessage(`{}`), Returns: json.RawMessage(`["Zwieback"]`), Calls: []takes.Call{
		{Kind: "call", Name: "http.fetch", Args: json.RawMessage(`["https://a.example/"]`), Result: json.RawMessage(`{"status":200,"body":"[{\"shop\":\"Zwieback\"},{\"shop\":\"Alnatura\"}]"}`)},
	}}
	_, _, err := MakeTake(t.Context(), s, takes.NewCleaner(src, nil), src, real)
	var m *Mattered
	if !errors.As(err, &m) || !errors.Is(err, ErrMattered) || len(m.Texts) == 0 {
		t.Fatalf("a filter that finds nothing any more made a take: %v", err)
	}
	made, stayed, err := MakeTake(t.Context(), s, takes.NewCleaner(src, []string{"Zwieback"}), src, real)
	if err != nil || string(made.Returns) != `["Zwieback"]` || !slices.Contains(stayed, "Zwieback") || strings.Contains(string(made.Calls[0].Result), "Alnatura") {
		t.Fatalf("%+v %v %v", made, stayed, err)
	}
}

func TestThePacksBesideOneAreKnown(t *testing.T) {
	t.Parallel()
	f := edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\ngoes_with:\n  letters: Reads the letters.\nsimilar:\n  letters: Parcels reads the shop; Letters reads the mail.")
	others := []packfile.Header{{ID: "letters", Name: "Letters of the day"}}
	h, _ := packfile.Parse(parcels, f[packfile.File])
	f[packfile.ReadmeFile] = packfile.Readme(h, f, map[string]string{"letters": "Letters of the day"})
	if got := Community(read(t, f), others); len(got) > 0 {
		t.Error(got)
	}
	if got := Community(read(t, f), nil); len(got) != 3 {
		t.Error(got)
	}
	itself := read(t, edit(good(), packfile.File, "popcan: 0.1.0", "popcan: 0.1.0\nsimilar:\n  "+parcels+": Parcels is Parcels."))
	if got := Community(itself, append(others, itself.Header)); len(got) != 2 || got[0].Code != codeWith || got[0].Line == 0 {
		t.Error(got)
	}
}

func TestEveryChoiceOfPartsIsTried(t *testing.T) {
	t.Parallel()
	const text = "name: notes\nservices:\n  notes:\n    image: registry.example.com/notes:1\n  more:\n    image: registry.example.com/more:1\n    profiles: [more]\n    privileged: true\nx-popcan:\n  version: 1\n  web: {service: notes, port: 80}\n  parts:\n    more: {name: More, text: One more.}\n"
	p := packfile.Pack{ID: "notes", Name: "Notes", Server: &packfile.ServerApp{}, Files: files{packfile.ComposeFile: []byte(text)}}
	if rep := checked(t, nil, nil, p); !slices.ContainsFunc(rep.Problems, func(x packfile.Problem) bool {
		return x.Code == "choice" && x.File == packfile.ComposeFile && x.Line == 8
	}) {
		t.Errorf("%+v", rep.Problems)
	}
}

func TestAServerAppThatIsNotSetUpIsNamed(t *testing.T) {
	t.Parallel()
	demo := files{}
	for name, f := range shelftest.Files(t, nil) {
		if in, ok := strings.CutPrefix(name, "packs/demo/"); ok {
			demo[in] = f.Data
		}
	}
	const signin = "signin:\n  way: accounts\n  person: [{path: /users, body: '{login} {password}'}]\n"
	const settings = "settings:\n  - name: one\n    says: One\n    do: [{method: PUT, path: /one}]\n    check: {path: /one}\n"
	with := func(setup string) files {
		f := maps.Clone(demo)
		f[packfile.TestFile] = []byte(`{"signIn":[{"method":"GET","path":"/","status":200}],"write":[{"method":"GET","path":"/","status":200}],"read":[{"method":"GET","path":"/","status":200}],"enter":{}}`)
		if setup != "" {
			f[packfile.SetupFile] = []byte(setup)
		}
		return f
	}
	none := with(settings)
	none[packfile.ComposeFile] = []byte("name: demo\nservices:\n  web:\n    image: docker.io/example/demo:1\nx-popcan:\n  version: 1\n  first: none\n  web: {service: web, port: 80, title: Demo}\n")
	none[packfile.TestFile] = []byte(`{"write":[{"method":"GET","path":"/","status":200}],"read":[{"method":"GET","path":"/","status":200}]}`)
	for name, x := range map[string]struct {
		pack files
		want []string
	}{
		"nothing":               {with(""), []string{"no signin", "no settings"}},
		"a sign-in":             {with(signin), []string{"no settings"}},
		"settings":              {with(settings), []string{"no signin"}},
		"both":                  {with(signin + settings), nil},
		"an app of no accounts": {none, nil},
	} {
		p := packfile.Pack{Files: x.pack}
		p.Header, _ = packfile.Parse("demo", x.pack[packfile.File])
		rep := checked(t, nil, nil, p)
		if slices.ContainsFunc(rep.Problems, func(q packfile.Problem) bool { return q.Code == "server-app" }) {
			t.Errorf("%s: %+v", name, rep.Problems)
		}
		if len(rep.Look) != len(x.want) || slices.ContainsFunc(x.want, func(w string) bool { return !strings.Contains(strings.Join(rep.Look, "\n"), w) }) {
			t.Errorf("%s: %q", name, rep.Look)
		}
	}
}
