package skills_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestAuthoringErrorsSayWhatToDo(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		files scripthost.Files
		want  []string
	}{
		"module name as a need": {scripthost.Files{"index.ts": `import { fn, assets } from "popcan"
export const sync = fn({ why: "Sync", needs: ["assets"] }, () => assets.save("x"))`}, []string{"function sync needs assets, which is not a capability", `assets.* functions need "widgets"`}},
		"module function as a need": {scripthost.Files{"index.ts": `import { fn, http } from "popcan"
export const get = fn({ why: "Get", needs: ["http.fetch"] }, () => http.fetch("https://a.example"))`}, []string{`http.* functions need "net"`}},
		"capability with a function name, every bad need at once": {scripthost.Files{"index.ts": `import { fn, http, db } from "popcan"
export const sync = fn({ why: "Sync", needs: ["db.write", "net.fetch"] }, () => http.fetch("https://a.example"))`}, []string{`function sync needs db.write, which is not a capability; db.* functions need "db"`, `function sync needs net.fetch, which is not a capability; use "net": needs are capabilities, not functions`}},
		"meta needs": {scripthost.Files{"index.ts": `import { fn } from "popcan"
export const meta = { name: "M", needs: ["assets"] }
export const a = fn({ why: "A" }, () => 1)`}, []string{"meta.needs has assets", `assets.* functions need "widgets"`}},
		"npm style sdk import": {scripthost.Files{"index.ts": `import { fn } from "@popcan/skill"
export const a = fn({ why: "A" }, () => 1)`}, []string{`module "@popcan/skill" imported by index.ts`, `the SDK module is "popcan"`}},
		"missing helper file": {scripthost.Files{"index.ts": `import { fn } from "popcan"
import { b } from "./lib/b"
export const a = fn({ why: "A" }, () => b)`}, []string{`module "./lib/b" imported by index.ts is not a file of the skill`}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			_, err := e.svc.Save(t.Context(), "probe", c.files, "first", "Owner")
			if err == nil {
				t.Fatal("saved")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("%q lacks %q", err, w)
				}
			}
			ps := e.svc.Problems(t.Context(), c.files, err)
			if len(ps) == 0 || !strings.Contains(ps[len(ps)-1].Message, c.want[len(c.want)-1]) {
				t.Fatalf("problems %+v", ps)
			}
		})
	}
}

func TestDatabaseNameErrorReachesTheScript(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	src := `import { fn, db } from "popcan"
export const meta = { name: "Iki" }
export const good = fn({ why: "Good", needs: ["db"] }, () => db.exec("iki", "CREATE TABLE IF NOT EXISTS t (id INTEGER)").rowsAffected)
export const named = fn({ why: "Named", needs: ["db"] }, () => db.exec("iki.db", "CREATE TABLE t (id INTEGER)"))
export const broken = fn({ why: "Broken", needs: ["db"] }, () => db.query("iki", "SELECT * FROM missing"))
`
	if _, err := e.svc.Save(ctx, "iki", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if out, err := e.svc.Call(ctx, owner, "iki#good", nil, skills.Hooks{}); err != nil {
		t.Fatal(string(out), err)
	}
	for ref, want := range map[string][]string{
		"iki#named":  {`database name "iki.db" is not allowed`, `drop ".db"`, "1-40 characters a-z, 0-9 and _"},
		"iki#broken": {"no such table: missing"},
	} {
		_, err := e.svc.Call(ctx, owner, ref, nil, skills.Hooks{})
		if !errors.Is(err, scripthost.ErrScript) {
			t.Fatalf("%s: %v", ref, err)
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Fatalf("%s: %q lacks %q", ref, err, w)
			}
		}
	}
}

func TestMissingFunctionListsTheExports(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	files := scripthost.Files{
		"index.ts": `import { fn } from "popcan"
export const meta = { name: "Iki" }
export const sync = fn({ why: "Sync" }, () => 1)`,
		"probe.ts": `import { fn } from "popcan"
export const probe = fn({ why: "Probe" }, () => 2)`,
	}
	if _, err := e.svc.Save(ctx, "iki", files, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "iki")
	want := []string{"skill iki has no function probe", "exported from index.ts", `export { probe } from "./file"`}
	check := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, skills.ErrNotFound) {
			t.Fatalf("%s: %v", label, err)
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Fatalf("%s: %q lacks %q", label, err, w)
			}
		}
	}
	_, err := e.svc.Call(ctx, agent, "iki#probe", nil, skills.Hooks{})
	check("main", err)
	if !strings.Contains(err.Error(), "its functions: sync.") {
		t.Fatalf("main functions: %v", err)
	}
	src := files["index.ts"] + "\nexport const other = fn({ why: \"Other\" }, () => 3)"
	if _, _, err := e.svc.SaveDraft(ctx, builtin, "Agent", "iki", []skills.FileChange{{Path: "index.ts", Content: &src}}, true, "x"); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Call(ctx, builtin, "iki#probe", nil, skills.Hooks{Draft: true, DryRun: true})
	check("draft", err)
	if !strings.Contains(err.Error(), "its functions: other, sync.") {
		t.Fatalf("draft functions: %v", err)
	}
	if _, err := e.svc.Call(ctx, builtin, "nope#probe", nil, skills.Hooks{Draft: true}); !errors.Is(err, skills.ErrNotFound) || !strings.Contains(err.Error(), "skill nope has neither a draft") {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(ctx, agent, "nope#probe", nil, skills.Hooks{}); !errors.Is(err, skills.ErrNotFound) || !strings.Contains(err.Error(), "no skill nope") {
		t.Fatal(err)
	}
}

func TestMissingImportIsUnprocessable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, err := e.svc.Save(t.Context(), "probe", scripthost.Files{"index.ts": `import { fn } from "@popcan/skill"
export const a = fn({ why: "A" }, () => 1)`}, "first", "Owner")
	var se huma.StatusError
	if !errors.As(skills.ErrToHTTP(err), &se) || se.GetStatus() != 422 || !strings.Contains(se.Error(), `the SDK module is "popcan"`) {
		t.Fatalf("%v", skills.ErrToHTTP(err))
	}
}
