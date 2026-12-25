package publicpage_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/workspace"
)

const licence = "MIT License\n\nCopyright (c) Example */ Inc.\n\nThis notice shall be included in all copies."

func modules(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "node_modules")
	if _, err := os.Stat(filepath.Join(dir, "react-dom", "package.json")); err != nil {
		t.Skip("no React in node_modules")
	}
	return dir
}

// installed are the packages of node_modules in place of the registry's.
type installed struct {
	t    *testing.T
	down atomic.Bool
	pins npmget.Pins
	// packages are the scripts of packages beside React's.
	packages map[string]string
	refuse   error
}

func (i *installed) Tree(_ context.Context, pins npmget.Pins) (npmget.Tree, error) {
	if i.down.Load() {
		return npmget.Tree{}, scripthost.ErrUnavailable
	}
	i.pins = pins
	if i.refuse != nil && len(pins) > 2 {
		return npmget.Tree{}, i.refuse
	}
	out := npmget.Tree{Files: map[string][]byte{}, Licences: map[string]string{}}
	for name, code := range i.packages {
		if pins[name] != "" {
			out.Licences[name+"@"+pins[name]] = licence
			out.Files["node_modules/"+name+"/package.json"] = []byte(`{"name":"` + name + `","main":"server.js"}`)
			out.Files["node_modules/"+name+"/server.js"] = []byte(code)
		}
	}
	root := modules(i.t)
	for _, name := range []string{"react", "react-dom", "scheduler"} {
		out.Licences[name+"@1.0.0"] = licence
		err := filepath.WalkDir(filepath.Join(root, name), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".js" && filepath.Ext(p) != ".json" {
				return err
			}
			b, err := os.ReadFile(p)
			rel, rerr := filepath.Rel(root, p)
			out.Files["node_modules/"+filepath.ToSlash(rel)] = b
			return errors.Join(err, rerr)
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

type counting struct {
	publicpage.Builder
	builds atomic.Int32
	bytes  atomic.Int64
}

func (c *counting) BuildPage(ctx context.Context, source string, packages map[string]string, files map[string][]byte) (runner.Page, error) {
	c.builds.Add(1)
	n := 0
	for _, b := range files {
		n += len(b)
	}
	c.bytes.Store(int64(n))
	return c.Builder.BuildPage(ctx, source, packages, files)
}

type env struct {
	q     *db.Queries
	sk    *skills.Service
	pages *publicpage.Service
	react *installed
	build *counting
}

func newEnv(t *testing.T) env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	engine := runnertest.New(t)
	builder, ok := engine.(publicpage.Builder)
	if !ok {
		t.Fatal("the test engine builds no pages")
	}
	e := env{q: st.Q, sk: skills.New(skills.MemoryRepo(time.Now), st.Q, engine, skills.Deps{}, time.Now), react: &installed{t: t}, build: &counting{Builder: builder}}
	e.pages = publicpage.New(publicpage.Options{Q: st.Q, Builder: e.build, Packages: e.react, Skills: e.sk, Types: checker(t)})
	e.sk.SetPrograms(workspace.PublicPage, e.pages)
	return e
}

// untyped builds pages without the type check, which takes most of the time.
func (e env) untyped(t *testing.T) *publicpage.Service {
	t.Helper()
	return publicpage.New(publicpage.Options{Q: e.q, Builder: e.build, Packages: e.react, Skills: e.sk})
}

var agent = skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}

func (e env) edit(t *testing.T, path, content string) skills.WorkspaceEdit {
	t.Helper()
	ch := skills.FileChange{Path: path, Content: &content}
	if content == "" {
		ch = skills.FileChange{Path: path, Delete: true}
	}
	out, err := e.sk.EditWorkspace(t.Context(), agent, "Agent", []skills.FileChange{ch}, false, "Edit a page")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e env) apply(t *testing.T) skills.ApplyResult {
	t.Helper()
	res, err := e.sk.ApplyWorkspace(t.Context(), agent, "Agent", "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

const pollPath = "public/poll/index.tsx"

func TestAPageIsSavedBuiltAndKeptAndIsNoSkill(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ed := e.edit(t, pollPath, publicpage.Poll)
	if len(ed.Problems) != 0 || len(ed.Modules) != 0 || len(ed.Programs) != 1 {
		t.Fatalf("draft %+v", ed)
	}
	want := skills.ProgramReport{Kind: "page", Name: "poll", Path: pollPath, Title: "Which day?", Functions: []string{"results", "vote"}, Shared: []string{"days"}}
	if got := ed.Programs[0]; got.Kind != want.Kind || got.Name != want.Name || got.Path != want.Path || got.Title != want.Title || !slices.Equal(got.Functions, want.Functions) || !slices.Equal(got.Shared, want.Shared) {
		t.Fatalf("report %+v", got)
	}
	if _, err := e.pages.Get(t.Context(), "poll"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a draft is kept as a page of main: %v", err)
	}
	res := e.apply(t)
	if !res.Applied || res.Review || len(res.Programs) != 1 || len(res.Modules) != 0 {
		t.Fatalf("applied %+v", res)
	}
	p, err := e.pages.Get(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Shared, []string{"days"}) || p.Title != "Which day?" || len(p.Functions) != 2 || !slices.Equal(p.Functions[0].Needs, []string{"db"}) {
		t.Fatalf("kept %+v", p)
	}
	if strings.Contains(p.Browser, "CREATE TABLE") || strings.Contains(p.Browser, "INSERT INTO") || !strings.Contains(p.Server, "CREATE TABLE") {
		t.Fatal("the halves are mixed")
	}
	if n := e.build.builds.Load(); n != 1 {
		t.Errorf("one source was built %d times", n)
	}
	if n := e.build.bytes.Load(); n > 2<<20 {
		t.Errorf("a build is sent %d bytes of React", n)
	}
	if e.react.pins["react"] != publicpage.React || e.react.pins["react-dom"] != publicpage.React {
		t.Errorf("pins %v", e.react.pins)
	}

	if list, err := e.sk.List(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("skills %v, %v", list, err)
	}
	if _, err := e.sk.Get(t.Context(), "poll"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("a page is a skill: %v", err)
	}
	for _, c := range []skills.Caller{{Kind: "owner"}, agent, {Kind: skills.CallerVisitor, List: map[string]skills.FunctionRights{"poll#results": {Needs: []string{"db"}}}}} {
		if _, err := e.sk.Call(t.Context(), c, "poll#results", json.RawMessage(`{}`), skills.Hooks{}); err == nil {
			t.Errorf("%s calls a page as a skill", c.Kind)
		}
	}

	e.edit(t, pollPath, "")
	if res := e.apply(t); !res.Applied {
		t.Fatalf("deleted %+v", res)
	}
	if _, err := e.pages.Get(t.Context(), "poll"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a deleted page stays: %v", err)
	}
}

func TestAPageThatFailsItsCheckDoesNotLand(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	change := func(old, new string) string {
		if !strings.Contains(publicpage.Poll, old) {
			t.Fatalf("the example has no %q", old)
		}
		return strings.Replace(publicpage.Poll, old, new, 1)
	}
	line := func(src, part string) int {
		before, _, _ := strings.Cut(src, part)
		return strings.Count(before, "\n") + 1
	}
	for name, c := range map[string]struct{ src, at, says string }{
		"the component reads the database": {change("{day}: ", "{db.tables.votes.count({})}{day}: "), "{db.tables", "stays on the server"},
		"a wrong call":                     {change("vote({ day })", "vote({ day: 1 })"), "vote({ day: 1 })", "TS2322"},
		"an unknown need":                  {change(`needs: ["db"]`, `needs: ["calendar.events"]`), "", "calendar.events"},
		"a need no stranger has":           {change(`needs: ["db"]`, `needs: ["codes"]`), "", "no page for visitors may have"},
		"a write that is not marked":       {change("    mutates: true,\n", ""), `db.exec("INSERT`, "add mutates: true"},
		"a forgotten need":                 {change(`votes: s.integer() })), needs: ["db"] }`, `votes: s.integer() })) }`), "const counted", `needs "db"`},
		"a title too long":                 {change("Which day?", strings.Repeat("x", 121)), "", "meta.title"},
		"a package":                        {"import x from \"lodash\"\n" + publicpage.Poll, "import x", "a page may import react"},
	} {
		at := 1
		if c.at != "" {
			at = line(c.src, c.at)
		}
		ed := e.edit(t, pollPath, c.src)
		if !slices.ContainsFunc(ed.Problems, func(p skills.CodeProblem) bool {
			return p.File == pollPath && p.Line == at && p.Severity == scripthost.SeverityError && strings.Contains(p.Message, c.says)
		}) {
			t.Errorf("%s: line %d, problems %+v", name, at, ed.Problems)
		}
		if res := e.apply(t); res.Applied || res.Review {
			t.Errorf("%s: it landed", name)
		}
	}
	if _, err := e.pages.Get(t.Context(), "poll"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestWithoutReactAPageIsSavedButDoesNotLand(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.react.down.Store(true)
	ed := e.edit(t, pollPath, publicpage.Poll)
	if len(ed.Problems) != 1 || ed.Problems[0].Severity != scripthost.SeverityWarning || !slices.Equal(ed.Changed, []string{pollPath}) {
		t.Fatalf("draft %+v", ed)
	}
	if _, err := e.sk.ApplyWorkspace(t.Context(), agent, "Agent", ""); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("applied: %v", err)
	}
	e.react.down.Store(false)
	if res := e.apply(t); !res.Applied {
		t.Fatalf("applied %+v", res)
	}
}

func TestAPageCarriesItsLicencesAndIsNeverWrittenIntoHTML(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	src := strings.Replace(publicpage.Poll, "<h1>Which day suits you?</h1>", `<h1>{"</script><script>alert(1)</script><!--"}</h1>`, 1)
	src = strings.Replace(src, `"Which day?"`, `"</title><script>alert(2)</script>"`, 1)
	if ed := e.edit(t, pollPath, src); len(ed.Problems) != 0 {
		t.Fatalf("problems %+v", ed.Problems)
	}
	e.apply(t)
	p, err := e.pages.Get(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	head, code, ok := strings.Cut(p.Browser, "\n*/\n")
	if !ok || !strings.HasPrefix(head, "/*!\n") || strings.Contains(head, "*/") || strings.Count(head, "shall be included in all copies") != 1 {
		t.Fatalf("notice %q", head)
	}
	for _, name := range []string{"react@", "react-dom@", "scheduler@"} {
		if !strings.Contains(head, name) {
			t.Errorf("the notice does not name %s", name)
		}
	}
	if !strings.Contains(code, "alert(1)") {
		t.Fatal("the text of the page is gone")
	}
	html, err := p.Document("")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "alert(1)") || strings.Contains(html, "<script>") || strings.Count(html, "<script") != 1 || !strings.Contains(html, `src="`+p.Script()+`"></script>`) || len(html) > 1000 {
		t.Fatalf("html %s", html)
	}
}

func TestAPageThatNoLongerBuildsKeepsItsLastBuild(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if err := e.pages.Keep(ctx, map[string]string{"poll": publicpage.Poll, "other": publicpage.Poll}); err != nil {
		t.Fatal(err)
	}
	was, err := e.pages.Get(ctx, "poll")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.pages.Keep(ctx, map[string]string{"poll": "export default 1"}); err == nil {
		t.Fatal("a page with errors is kept without a word")
	}
	now, err := e.pages.Get(ctx, "poll")
	if err != nil || now.Version != was.Version || now.Browser != was.Browser {
		t.Fatalf("the last build is gone: %v", err)
	}
	if _, err := e.pages.Get(ctx, "other"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a page main does not hold stays: %v", err)
	}
}

func TestPagesAreBuiltWithTheReactTheTypesAreOf(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(modules(t), "react", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(b, &m) != nil || m.Version != publicpage.React {
		t.Fatalf("pages use React %s, the repository %s", publicpage.React, m.Version)
	}
}
