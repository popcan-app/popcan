package skills_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
)

func libraryFiles(t *testing.T) scripthost.Files {
	t.Helper()
	all, err := skills.ServiceExamples()
	if err != nil || all["library"] == nil {
		t.Fatal(err, all)
	}
	return maps.Clone(all["library"])
}

func library(t *testing.T, change func(*skills.Deps)) env {
	t.Helper()
	e := newEnvWith(t, change)
	if _, err := e.svc.Save(t.Context(), "library", libraryFiles(t), "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "library")
	return e
}

func change(t *testing.T, e env, slug string, files map[string]string) skills.ApplyResult {
	t.Helper()
	var ch []skills.FileChange
	for p, src := range files {
		ch = append(ch, skills.FileChange{Path: p, Content: new(src)})
	}
	if _, ps, err := e.svc.SaveDraft(t.Context(), builtin, "Agent", slug, ch, false, "Edit"); err != nil {
		t.Fatal(err, ps)
	}
	res, err := e.svc.ApplyDraft(t.Context(), builtin, "Agent", slug, "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestTheExampleServiceChecksAndPassesItsTests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	wd, _ := os.Getwd()
	if tsc := typecheck.Find("", wd); tsc != "" {
		e.svc.SetTypeScript(tsc)
	}
	files := libraryFiles(t)
	meta, fns, ps, err := e.svc.CheckProblems(t.Context(), files)
	if err != nil || len(ps) > 0 {
		t.Fatal(err, ps)
	}
	if meta.Name != "City library" || meta.Service == nil || meta.Service.Check == nil || meta.Service.Check.Tool != "search" {
		t.Fatalf("meta %+v", meta)
	}
	tools := []string{}
	for _, f := range fns {
		if f.Tool {
			tools = append(tools, f.Name)
		}
	}
	slices.Sort(tools)
	if !slices.Equal(tools, []string{"loans", "search"}) {
		t.Fatal(tools)
	}
	run := e.svc.TestFiles(t.Context(), "library", files)
	if run.Error != "" || len(run.Results) != 2 || !run.Results[0].OK || !run.Results[1].OK {
		t.Fatalf("%+v", run)
	}
}

func TestAServiceLivesInServices(t *testing.T) {
	t.Parallel()
	e := library(t, nil)
	sk, err := e.svc.Get(t.Context(), "library")
	if err != nil || sk.Kind != "service" {
		t.Fatal(sk.Kind, err)
	}
	if m, ok := e.svc.Repo().ModuleOf("library"); !ok || m.Dir() != "services/library" {
		t.Fatal(m, ok)
	}
}

func TestWhatAServiceMustHave(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, tc := range map[string]struct {
		edit func(scripthost.Files)
		want string
	}{
		"no test": {func(f scripthost.Files) { delete(f, "test.ts") }, "needs a test"},
		"a check that does": {func(f scripthost.Files) {
			f["index.ts"] = strings.Replace(f["index.ts"], `description: "Find books`, `mutates: true, description: "Find books`, 1)
		}, "changes things"},
		"an unknown check": {func(f scripthost.Files) {
			f["index.ts"] = strings.Replace(f["index.ts"], `tool: "search"`, `tool: "find"`, 1)
		}, "no tool of the service"},
		"a wrong check": {func(f scripthost.Files) {
			f["index.ts"] = strings.Replace(f["index.ts"], `{ query: "atlas" }`, `{ q: "atlas" }`, 1)
		}, "check.input"},
		"codes": {func(f scripthost.Files) {
			f["index.ts"] = strings.Replace(f["index.ts"], `needs: ["net"],`, `needs: ["net", "codes"],`, 1)
		}, "no program from outside"},
	} {
		t.Run(name, func(t *testing.T) {
			files := libraryFiles(t)
			tc.edit(files)
			_, _, ps, _ := e.svc.CheckProblems(t.Context(), files)
			if !slices.ContainsFunc(ps, func(p skills.CodeProblem) bool { return p.Severity == "error" && strings.Contains(p.Message, tc.want) }) {
				t.Fatalf("%+v", ps)
			}
		})
	}
}

func TestToolsKeepWhatProgramsRelyOn(t *testing.T) {
	t.Parallel()
	input := `s.object({ query: s.string({ minLength: 1, maxLength: 80 }) })`
	for name, tc := range map[string]struct{ from, to, want string }{
		"other code":         {`"the library answered "`, `"the library said "`, ""},
		"an optional input":  {input, `s.object({ query: s.string({ minLength: 1, maxLength: 80 }), author: s.optional(s.string()) })`, ""},
		"wider":              {`maxLength: 80`, `maxLength: 90`, ""},
		"a required input":   {input, `s.object({ query: s.string({ minLength: 1, maxLength: 80 }), author: s.string() })`, "breaks programs that call search: author is required now"},
		"an input is gone":   {input, `s.object({ })`, "breaks programs that call search: query is gone"},
		"another type":       {input, `s.object({ query: s.number() })`, "breaks programs that call search: query takes another type"},
		"tighter":            {`maxLength: 80`, `maxLength: 8`, "breaks programs that call search: query has tighter limits"},
		"a tool is gone":     {`export const loans = tool(`, `export const lent = tool(`, "programs call loans, and it is gone"},
		"what it says":       {`description: "Find books`, `description: "Seek books`, "search describes itself differently to programs"},
		"what an input says": {`maxLength: 80`, `maxLength: 80, description: "Words"`, "search describes itself differently to programs"},
		"what a choice says": {input, `s.object({ query: { anyOf: [s.string({ minLength: 1, maxLength: 80 }), s.number({ description: "Words" })] } })`, "search describes itself differently to programs"},
		"what it answers":    {`free: s.boolean()`, `free: s.any()`, "search changes what it returns"},
		"a new tool's right": {`export const loans`, "export const more = tool({ description: \"More\", input: s.object({}), output: s.any() }, () => 1)\nexport const loans", "new function more"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := library(t, nil)
			files := libraryFiles(t)
			next := map[string]string{"index.ts": strings.Replace(files["index.ts"], tc.from, tc.to, 1)}
			if next["index.ts"] == files["index.ts"] {
				t.Fatal("nothing changed")
			}
			drop := map[string]string{"an input is gone": "query", "a tool is gone": "loans", "another type": "number"}[name]
			if drop != "" {
				next["test.ts"] = "import { expect, test } from \"popcan/test\"\ntest(\"runs\", () => { expect(1).toBe(1) })\n"
				next["index.ts"] = strings.Replace(next["index.ts"], "check: { tool: \"search\", input: { query: \"atlas\" } },", "", 1)
			}
			if name == "a required input" {
				next["index.ts"] = strings.Replace(next["index.ts"], `{ query: "atlas" }`, `{ query: "atlas", author: "x" }`, 1)
				next["test.ts"] = strings.Replace(files["test.ts"], `{ query: "atlas" }`, `{ query: "atlas", author: "x" }`, 1)
			}
			res := change(t, e, "library", next)
			if tc.want == "" {
				if !res.Applied {
					t.Fatalf("%+v", res)
				}
				return
			}
			if res.Applied || !res.Review || !slices.Contains(res.Reasons, tc.want) {
				t.Fatalf("%+v", res)
			}
		})
	}
}

func TestAKeyGoesIntoTheRequestAndNowhereElse(t *testing.T) {
	t.Parallel()
	const value = "invented-key-value-1"
	var sent []fetch.Request
	filled := true
	e := library(t, func(d *skills.Deps) {
		d.Fetch = func(_ context.Context, r fetch.Request) (fetch.Response, error) {
			sent = append(sent, r)
			return fetch.Response{Status: 200, Headers: map[string]string{"Etag": value}, Encoding: "text", Body: `{"loans":[{"title":"` + value + `","due":"2026-02-01"}]}`}, nil
		}
		d.Keys = func(_ context.Context, slug string, sl declare.DeclaredSlot, _ int) (skills.OpenedKey, error) {
			if slug != "library" || sl.Key != "library" {
				t.Error(slug, sl)
			}
			if !filled {
				return skills.OpenedKey{}, skills.ErrNoKeyValue
			}
			return skills.OpenedKey{Value: value}, nil
		}
	})
	if _, err := e.svc.Call(t.Context(), owner, "library#refresh", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].Secret == nil || sent[0].Secret.Name != "Authorization" || sent[0].Secret.Value != "Bearer "+value || len(sent[0].Headers) != 0 {
		t.Fatalf("%+v", sent)
	}
	if b, _ := json.Marshal(sent); strings.Contains(string(b), value) {
		t.Fatal("the key can be written down with the request")
	}
	out, err := e.svc.Call(t.Context(), owner, "library#loans", nil, skills.Hooks{})
	if err != nil || strings.Contains(string(out), value) || !strings.Contains(string(out), "[hidden]") {
		t.Fatal(string(out), err)
	}
	filled = false
	if _, err := e.svc.Call(t.Context(), owner, "library#refresh", nil, skills.Hooks{}); err == nil || !strings.Contains(err.Error(), "has not filled") {
		t.Fatal(err)
	}
	if len(sent) != 1 {
		t.Fatal("asked without the key")
	}
}

func TestAKeyGoesToItsOwnSitesOnly(t *testing.T) {
	t.Parallel()
	opened := 0
	e := newEnvWith(t, func(d *skills.Deps) {
		d.Fetch = func(context.Context, fetch.Request) (fetch.Response, error) {
			return fetch.Response{Status: 200, Encoding: "text", Body: "{}"}, nil
		}
		d.Keys = func(context.Context, string, declare.DeclaredSlot, int) (skills.OpenedKey, error) {
			opened++
			return skills.OpenedKey{Value: "invented-key-value-1"}, nil
		}
	})
	files := libraryFiles(t)
	files["index.ts"] = `import { defineService, http, s, tool } from "popcan/service"
export default defineService({ title: "Probe", description: "Probe", hosts: ["library.example.com", "*.example.org"] })
export const ask = tool({ description: "Ask", input: s.object({ url: s.string(), key: s.any() }), output: s.any(), needs: ["net"] }, ({ url, key }) => http.fetch(url, { headers: { "X-Mine": "1" }, key }).status)
`
	if _, err := e.svc.Save(t.Context(), "probe", files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "probe")
	for name, tc := range map[string]struct {
		in, want string
		draft    bool
	}{
		"its site":       {in: `{"url":"https://library.example.com/a","key":{"slot":"library","header":"X-Api-Key"}}`},
		"another host":   {in: `{"url":"https://a.example.org/a","key":{"slot":"library"}}`, want: "goes only to"},
		"another slot":   {in: `{"url":"https://library.example.com/a","key":{"slot":"bank"}}`, want: "has not approved"},
		"a cookie":       {in: `{"url":"https://library.example.com/a","key":{"slot":"library","header":"Cookie"}}`, want: "key.header"},
		"set twice":      {in: `{"url":"https://library.example.com/a","key":{"slot":"library","header":"x-mine"}}`, want: "leave it out"},
		"a value in key": {in: `{"url":"https://library.example.com/a","key":{"slot":"library","value":"x"}}`, want: "never holds one"},
		"http":           {in: `{"url":"http://library.example.com/a","key":{"slot":"library"}}`, want: "goes only to https"},
	} {
		t.Run(name, func(t *testing.T) {
			before := opened
			_, err := e.svc.Call(t.Context(), owner, "probe#ask", json.RawMessage(tc.in), skills.Hooks{})
			if tc.want == "" {
				if err != nil || opened != before+1 {
					t.Fatal(err, opened)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || opened != before {
				t.Fatal(err, opened)
			}
		})
	}
	if _, _, err := e.svc.SaveDraft(t.Context(), builtin, "Agent", "probe", []skills.FileChange{{Path: "index.ts", Content: new(files["index.ts"] + "\n")}}, false, "Edit"); err != nil {
		t.Fatal(err)
	}
	before := opened
	_, err := e.svc.Call(t.Context(), builtin, "probe#ask", json.RawMessage(`{"url":"https://library.example.com/a","key":{"slot":"library"}}`), skills.Hooks{Draft: true})
	if err == nil || !strings.Contains(err.Error(), "a draft gets no key") || opened != before {
		t.Fatal(err, opened)
	}
	files["index.ts"] += "\n"
	if _, err := e.svc.Save(t.Context(), "probe", files, "Next", "Owner"); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Call(t.Context(), owner, "probe#ask", json.RawMessage(`{"url":"https://library.example.com/a","key":{"slot":"library"}}`), skills.Hooks{})
	if err == nil || !strings.Contains(err.Error(), "nor does a version nobody approved") || opened != before {
		t.Fatal(err, opened)
	}
}

func TestAProposedServiceIsNamedWithItsProposal(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	res := change(t, e, "library", libraryFiles(t))
	l, err := e.svc.ServiceDrafts(t.Context())
	if err != nil || !res.Review || len(l) != 1 || l[0].Slug != "library" || l[0].Proposal != res.Apply {
		t.Fatalf("%+v %+v %v", res, l, err)
	}
	if err := e.svc.DiscardProposal(t.Context(), res.Apply); err != nil {
		t.Fatal(err)
	}
	if l, err = e.svc.ServiceDrafts(t.Context()); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}
