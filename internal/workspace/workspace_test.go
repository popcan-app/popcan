package workspace

import (
	"errors"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var goodPaths = []string{
	"apps/com.vinted/index.ts", "apps/com.vinted/.agents/rules/style.md", "apps/com.vinted/.agents/decisions.md", "apps/com.vinted/AGENTS.local.md",
	"browser/vinted/lib/parse.ts", "workflows/daily/fixtures/a.json", "shared/money.ts", "shared/deep/x.test.ts", "tasks/daily/TASK.md",
	"widgets/spend/index.ts", "widgets/spend/index.tsx", "widgets/spend/pages/scan.tsx", "pages/home/index.ts", "AGENTS.local.md", "package.json", ".agents/skills/mail/SKILL.md", ".agents/workflows/x.md", ".agents/decisions.md",
}

var badPaths = []string{
	"", "/etc/passwd", "../x", "apps/../x", "apps//x.ts", "apps/com.vinted/../../x", "./shared/x.ts", "shared/x.ts/", "shared/", ".git/config", "shared/.git/config", ".gitignore",
	"apps/com.vinted", "apps/com.vinted/", "apps/vinted/index.ts", "apps/com.vinted/runs/1.json", "apps/com.vinted/RUNS/1.json", "apps/com.vinted/AGENTS.md", "apps/com.vinted/lib/AGENTS.md",
	"apps/com.vinted/node_modules/x.js", "shared/Node_Modules/x.js", "bunfig.toml", "shared/bunfig.toml", "widgets/w/BunFig.toml", "widgets/w/.bunfig.toml", ".npmrc", "widgets/w/.npmrc", "apps/com.vinted/lib/.agents/rules/x.md", "apps/com.vinted/.agents/x.md", "apps/com.vinted/.agents/rules", ".agents/rules/.agents/x.md",
	"browser/UPPER/index.ts", "workflows/types/index.ts", "tasks/Daily/TASK.md", "AGENTS.md", "tsconfig.json", "README.md", "other/x.ts", ".popcan/popcan.d.ts", ".agents", ".agents/x.md",
	"shared/a\\b.ts", "shared/a:b.ts", "shared/a\x00.ts", "shared/\u202ea.ts", "shared/a.", "shared/a /b.ts", "shared/" + strings.Repeat("a", 200), "APPS/com.vinted/index.ts",
	"widgets/spend.tsx", "widgets/Spend/index.tsx", "widgets/types/index.tsx", "widgets/spend/runs/x.json", "widgets/spend/AGENTS.md",
}

func TestCheckPath(t *testing.T) {
	for _, p := range goodPaths {
		if err := CheckPath(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range badPaths {
		if err := CheckPath(p); !errors.Is(err, ErrPath) {
			t.Errorf("%q is allowed: %v", p, err)
		}
	}
	for _, p := range []string{"index.ts", "a/b/c.json", ".agents/rules/x.md", "AGENTS.local.md", "README.md"} {
		if err := CheckModulePath(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"", "AGENTS.md", "runs/x", "node_modules/a", "../x", ".env", "a/.agents/rules/x.md", ".agents/x"} {
		if err := CheckModulePath(p); !errors.Is(err, ErrPath) {
			t.Errorf("%q is allowed in a module: %v", p, err)
		}
	}
}

func FuzzCheckPath(f *testing.F) {
	for _, p := range append(slices.Clone(goodPaths), badPaths...) {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if CheckPath(p) != nil {
			return
		}
		if path.Clean(p) != p || path.IsAbs(p) || len(p) > MaxPath {
			t.Fatalf("%q is not plain", p)
		}
		for i, seg := range strings.Split(p, "/") {
			if seg == ".." || strings.EqualFold(seg, ".git") || strings.EqualFold(seg, "node_modules") || strings.HasPrefix(seg, ".") && (seg != Agents || i != 0 && i != 2) {
				t.Fatalf("%q has %q", p, seg)
			}
		}
		if m, rest, ok := Split(p); ok && (!ValidSlug(m.Slug) || m.Dir()+"/"+rest != p) {
			t.Fatalf("%q is in %+v", p, m)
		}
	})
}

func TestModules(t *testing.T) {
	tree := Tree{}
	for _, p := range []string{"apps/lt.iki.app/index.ts", "apps/nodots/index.ts", "apps/com.x.y/lib/index.ts", "browser/vinted/index.ts", "workflows/daily/index.ts", "shared/index.ts", "index.ts", "widgets/scan-docs/index.tsx", "widgets/half/index.ts"} {
		tree[p] = Blob{Hash: p}
	}
	want := []Module{{Workflow, "daily", "daily"}, {App, "lt.iki.app", "lt-iki-app"}, {Widget, "scan-docs", "scan-docs"}, {Browser, "vinted", "vinted"}}
	if got := tree.Modules(); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	for _, m := range want {
		if back, ok := ModuleAt(m.Dir()); !ok || back != m {
			t.Fatal(back, ok)
		}
	}
	for _, p := range []string{"package.json", "shared/CLAUDE.md", "apps/x.y/gemini.md", "lib/Agents.md"} {
		if !Steers(p) {
			t.Error(p)
		}
	}
	if !Instructions("apps/x.y/.agents/rules/a.md") || !Instructions("tasks/a/TASK.md") || !Instructions("AGENTS.local.md") || Instructions("shared/agents.ts") || Instructions("apps/x.y/index.ts") {
		t.Fatal("instructions")
	}
}

func closure(files, shared map[string]string) []string {
	return slices.Sorted(maps.Keys(Closure(files, func(p string) (string, bool) { src, ok := shared[p]; return src, ok })))
}

func TestClosure(t *testing.T) {
	shared := map[string]string{
		"a.ts": `import { b } from "./deep/b"`, "deep/b.ts": `export { c } from "../c"`, "c.ts": "", "c/index.ts": "", "data.json": "{}", "unused.ts": `import "./a"`,
		"loop1.ts": `import "./loop2"`, "loop2.ts": `import "./loop1"`,
	}
	for name, c := range map[string]struct {
		file, src string
		want      []string
	}{
		"none":                                {"index.ts", `import { a } from "./a"`, nil},
		"transitive, and all a name can mean": {"index.ts", `import { a } from "../../shared/a"`, []string{"a.ts", "c.ts", "c/index.ts", "deep/b.ts"}},
		"from a folder":                       {"lib/x.ts", `import d from "../../../shared/data.json"`, []string{"data.json"}},
		"wrong depth":                         {"lib/x.ts", `import d from "../../shared/data.json"`, nil},
		"single quotes":                       {"index.ts", `import '../../shared/loop1'`, []string{"loop1.ts", "loop2.ts"}},
		"dynamic":                             {"index.ts", "await import(`../../shared/c`)", []string{"c.ts", "c/index.ts"}},
		"around":                              {"index.ts", `import "../../shared/../shared/./c.ts"`, []string{"c.ts"}},
		"another skill":                       {"index.ts", `import "../other/index.ts"`, nil},
		"a name like shared":                  {"index.ts", `import "../../shared2/c.ts"`, nil},
		"out and in again":                    {"index.ts", `import "../../../skills/shared/c.ts"`, nil},
	} {
		if got := closure(map[string]string{c.file: c.src}, shared); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func FuzzClosure(f *testing.F) {
	f.Add("index.ts", `import "../../shared/a"`, `import "./b"`)
	f.Add("x/y.ts", "`../../../shared/b`", `import "../../apps/x.y/index"`)
	f.Fuzz(func(t *testing.T, name, src, shared string) {
		files := map[string]string{"a.ts": shared, "b.ts": "", "c/index.ts": shared}
		for p := range Closure(map[string]string{name: src}, func(p string) (string, bool) {
			if path.Clean(p) != p || strings.HasPrefix(p, "..") {
				t.Fatalf("asked for %q", p)
			}
			s, ok := files[p]
			return s, ok
		}) {
			if _, ok := files[p]; !ok {
				t.Fatal(p)
			}
		}
		Strays(map[string]string{name: src}, false)
		Strays(map[string]string{name: src}, true)
	})
}

func TestStrays(t *testing.T) {
	got := Strays(map[string]string{"index.ts": "import \"./a\"\nimport { x } from '../other/index'\nimport { y } from \"../../shared/y\"\nconst s = \"../text\"\n", "notes.md": `import "../x"`}, false)
	if len(got) != 1 || got[0] != (Stray{"index.ts", 2, "../other/index"}) {
		t.Fatal(got)
	}
	if got = Strays(map[string]string{"a.ts": "import \"./b\"\nimport \"../apps/x.y/index\"\n"}, true); len(got) != 1 || got[0].Line != 2 {
		t.Fatal(got)
	}
}

func treeOf(kv ...string) Tree {
	t := Tree{}
	for i := 0; i < len(kv); i += 2 {
		t[kv[i]] = Blob{Hash: kv[i+1]}
	}
	return t
}

func TestMerge(t *testing.T) {
	base := treeOf("a", "1", "b", "1", "c", "1")
	for name, c := range map[string]struct {
		main, draft, want Tree
		conflicts         []string
	}{
		"apart":               {treeOf("a", "2", "b", "1", "c", "1"), treeOf("a", "1", "b", "2", "c", "1"), treeOf("a", "2", "b", "2", "c", "1"), nil},
		"both the same":       {treeOf("a", "2", "b", "1", "c", "1"), treeOf("a", "2", "b", "1", "c", "1"), treeOf("a", "2", "b", "1", "c", "1"), nil},
		"both":                {treeOf("a", "2", "b", "1", "c", "1"), treeOf("a", "3", "b", "1", "c", "1"), treeOf("a", "3", "b", "1", "c", "1"), []string{"a"}},
		"delete and change":   {treeOf("a", "2", "b", "1", "c", "1"), treeOf("b", "1", "c", "1"), treeOf("b", "1", "c", "1"), []string{"a"}},
		"deletes":             {treeOf("b", "1", "c", "1"), treeOf("a", "1", "c", "1"), treeOf("c", "1"), nil},
		"added by both":       {treeOf("a", "1", "b", "1", "c", "1", "n", "1"), treeOf("a", "1", "b", "1", "c", "1", "n", "2"), treeOf("a", "1", "b", "1", "c", "1", "n", "2"), []string{"n"}},
		"a file and a folder": {treeOf("a", "1", "b", "1", "c", "1", "n", "1"), treeOf("a", "1", "b", "1", "c", "1", "n/x", "2"), treeOf("a", "1", "b", "1", "c", "1", "n", "1", "n/x", "2"), []string{"n"}},
	} {
		got, rebased, conflicts := Merge(base, c.main, c.draft, nil)
		if !maps.Equal(got, c.want) || !slices.Equal(conflicts, c.conflicts) {
			t.Errorf("%s: %v %v", name, got, conflicts)
		}
		if again, _, twice := Merge(rebased, c.main, got, nil); !maps.Equal(again, got) || !slices.Equal(twice, conflicts) {
			t.Errorf("%s: a rebased draft is not the same draft: %v %v", name, again, twice)
		}
	}
	got, _, conflicts := Merge(base, treeOf("a", "2", "b", "1", "c", "1"), treeOf("a", "3", "b", "3", "c", "1"), func(p string) bool { return p == "b" })
	if len(conflicts) != 0 || !maps.Equal(got, treeOf("a", "2", "b", "3", "c", "1")) {
		t.Fatal(got, conflicts)
	}
}

// TestMergeOfModules: a file never lands in a folder that holds no module, nor beside the module of that name.
func TestMergeOfModules(t *testing.T) {
	base := treeOf("workflows/a-b/index.ts", "1")
	for name, c := range map[string]struct {
		base, main, draft Tree
		conflicts         []string
	}{
		"deleted":          {base, Tree{}, treeOf("workflows/a-b/index.ts", "1", "workflows/a-b/x.ts", "1"), []string{"workflows/a-b/x.ts"}},
		"moved":            {base, treeOf("apps/a.b/index.ts", "1"), treeOf("workflows/a-b/index.ts", "1", "workflows/a-b/x.ts", "1"), []string{"workflows/a-b/x.ts"}},
		"made twice":       {Tree{}, treeOf("browser/a-b/index.ts", "1"), treeOf("workflows/a-b/index.ts", "1"), []string{"workflows/a-b/index.ts"}},
		"made by a draft":  {Tree{}, Tree{}, treeOf("workflows/a-b/index.ts", "1", "workflows/a-b/x.ts", "1"), nil},
		"moved by a draft": {base, base, treeOf("apps/a.b/index.ts", "1", "apps/a.b/x.ts", "1"), nil},
	} {
		got, rebased, conflicts := Merge(c.base, c.main, c.draft, nil)
		if !slices.Equal(conflicts, c.conflicts) {
			t.Errorf("%s: %v", name, conflicts)
		}
		if _, _, again := Merge(rebased, c.main, got, nil); !slices.Equal(again, c.conflicts) {
			t.Errorf("%s: forgotten: %v", name, again)
		}
	}
	if got := treeOf("workflows/a-b/x.ts", "1", "apps/a.b/lib/y.ts", "1", "browser/c/index.ts", "1", "shared/a-b/z.ts", "1").Folders("a-b"); !slices.Equal(got, []string{"apps/a.b", "workflows/a-b"}) {
		t.Error(got)
	}
}

// FuzzMerge checks that no side's change is lost without a word: each path is as one side left it, and a path both changed apart is named.
func FuzzMerge(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3}, []byte{1, 1, 2, 3}, []byte{0, 1, 3, 3})
	f.Fuzz(func(t *testing.T, a, b, c []byte) {
		build := func(in []byte) Tree {
			out := Tree{}
			for i, v := range in[:min(len(in), 20)] {
				if v%4 != 0 {
					out[string(rune('a'+i))] = Blob{Hash: string(rune('0' + v%4))}
				}
			}
			return out
		}
		base, main, draft := build(a), build(b), build(c)
		got, _, conflicts := Merge(base, main, draft, nil)
		for i := range 20 {
			p := string(rune('a' + i))
			mine, theirs := draft[p] != base[p], main[p] != base[p]
			want := main[p]
			if mine {
				want = draft[p]
			}
			if got[p] != want {
				t.Fatalf("%s is %v, want %v", p, got[p], want)
			}
			if clash := mine && theirs && main[p] != draft[p]; clash != slices.Contains(conflicts, p) {
				t.Fatalf("%s: conflicts %v", p, conflicts)
			}
		}
	})
}

func TestParseTask(t *testing.T) {
	got, err := ParseTask("---\ntitle: \"Morning mail\"\ncron: 0 9 * * 1\nenabled: false\nmodel: fast\n# a note\n---\n\nRead the mail.\n---\nAnd the rest.\n")
	if err != nil || !reflect.DeepEqual(got, PromptTask{Title: "Morning mail", Cron: "0 9 * * 1", Model: "fast", Prompt: "Read the mail.\n---\nAnd the rest."}) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err = ParseTask("---\r\ntitle: Once\r\n---\r\nDo it\r\n"); err != nil || !got.Enabled || got.Cron != "" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = ParseTask("---\ntitle: Bills\nhook: mail\nfrom: @shop.example, Bills@Bank.example\nwords: invoice\nprofile: 10\nmodel: agent\n---\nSum it up")
	if err != nil || got.Hook == nil || got.Profile != 10 || got.Model != "" || !slices.Equal(got.Hook.From, []string{"@shop.example", "bills@bank.example"}) || !slices.Equal(got.Hook.Words, []string{"invoice"}) {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = ParseTask("---\ntitle: Radio\nevent: server-started\nleave-open: true\n---\nOpen the radio")
	if out, eerr := got.Encode(); err != nil || eerr != nil || !got.LeaveOpen || !strings.Contains(out, "leave-open: true\n") {
		t.Fatalf("%+v %v %v\n%s", got, err, eerr, out)
	}
	if _, err := ParseTask("---\ntitle: Radio\nleave-open: yes\n---\nOpen the radio"); err == nil {
		t.Fatal("leave-open: yes was taken")
	}
	got, err = ParseTask("---\ntitle: Weather\nevery: Daily\naround: 07:00\n---\nCheck it")
	if err != nil || got.Every != "daily around 07:00" {
		t.Fatalf("%+v %v", got, err)
	}
	if out, err := got.Encode(); err != nil || !strings.Contains(out, "every: daily\naround: 07:00\n") {
		t.Fatalf("%q %v", out, err)
	}
	if got, err = ParseTask("---\ntitle: Clean\nevery: weekly\nwindow: service\n---\nTidy"); err != nil || got.Every != "weekly window service" {
		t.Fatalf("%+v %v", got, err)
	}
	for name, src := range map[string]string{
		"every 10 minutes": "---\ntitle: x\nevery: 10m\n---\nx", "around alone": "---\ntitle: x\naround: 07:00\n---\nx",
		"hourly around": "---\ntitle: x\nevery: hourly\naround: 07:00\n---\nx", "every and cron": "---\ntitle: x\nevery: daily\ncron: 0 9 * * 1\n---\nx",
		"around and window": "---\ntitle: x\nevery: daily\naround: 07:00\nwindow: service\n---\nx", "every month": "---\ntitle: x\nevery: monthly\n---\nx",
		"everything by mail": "---\ntitle: x\nhook: mail\n---\nx", "a filter alone": "---\ntitle: x\nwords: invoice\n---\nx", "two starts": "---\ntitle: x\ncron: 0 9 * * 1\nevent: server-started\n---\nx",
		"no such event": "---\ntitle: x\nevent: rain\n---\nx", "a model by name": "---\ntitle: x\nmodel: some-model\n---\nx", "profile": "---\ntitle: x\nprofile: -1\n---\nx",
		"too much to ask": "---\ntitle: x\n---\n" + strings.Repeat("x", MaxTaskPrompt+1),
		"empty":           "", "no header": "Do it", "open header": "---\ntitle: x\n", "no title": "---\ncron: 0 9 * * 1\n---\nx", "no text": "---\ntitle: x\n---\n \n",
		"cron": "---\ntitle: x\ncron: whenever\n---\nx", "unknown key": "---\ntitle: x\nscopes: all\n---\nx", "twice": "---\ntitle: x\ntitle: y\n---\nx",
		"quotes": "---\ntitle: \"x\n---\nx", "not a bool": "---\ntitle: x\nenabled: yes\n---\nx", "long": "---\ntitle: x\n---\n" + strings.Repeat("x", MaxTaskBytes), "bytes": "---\ntitle: \xff\n---\nx",
	} {
		if _, err := ParseTask(src); !errors.Is(err, ErrTask) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzParseTask(f *testing.F) {
	f.Add("---\ntitle: x\ncron: 0 9 * * 1\n---\nDo it")
	f.Add("---\n---\n---\n")
	f.Add("---\ntitle: x\nevery: weekly\naround: mon 07:00\n---\nDo it")
	f.Add("---\ntitle: x\nevery: daily\nwindow: service\n---\nDo it")
	f.Add("---\ntitle: 'a'\nhook: notification\napp: com.shop.example\nfrom: Anna, Bob\nwords: parcel\nenabled: false\n---\n---\nx")
	f.Fuzz(func(t *testing.T, src string) {
		p, err := ParseTask(src)
		if err != nil {
			if !errors.Is(err, ErrTask) {
				t.Fatal(err)
			}
			return
		}
		if p.Title == "" || p.Prompt == "" || len([]rune(p.Title)) > maxTaskTitle || strings.Contains(p.Title, "\n") {
			t.Fatalf("%+v", p)
		}
		out, err := p.Encode()
		if err != nil {
			t.Fatalf("%+v does not go back: %v", p, err)
		}
		if again, err := ParseTask(out); err != nil || !reflect.DeepEqual(again, p) {
			t.Fatalf("%+v came back as %+v: %v", p, again, err)
		}
	})
}

type ticker struct{ t time.Time }

func (c *ticker) now() time.Time { return c.t }

func TestLeases(t *testing.T) {
	c := &ticker{time.Unix(1000, 0)}
	l := NewLeases(c.now)
	var yields []string
	l.OnYield(func(slug string) {
		l.Of(slug) // a hook may ask back
		yields = append(yields, slug)
	})
	live, other, repair := Editor{Actor: "a", Label: "Chat"}, Editor{Actor: "b"}, Editor{Actor: "r", Background: true}
	take := func(e Editor, force bool) error { return l.Take("m", e, force) }
	if err := take(live, false); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(LeaseIdle - time.Second)
	if err := take(other, false); !errors.Is(err, ErrEditing) || !strings.Contains(err.Error(), "Chat") {
		t.Fatal(err)
	}
	l.Touch("b", "m")
	l.Touch("a")
	c.t = c.t.Add(LeaseIdle - time.Second)
	if got, ok := l.Of("m"); !ok || got.Actor != "a" || got.Since != time.Unix(1000, 0) {
		t.Fatal("activity renews", got, ok)
	}
	if err := take(Editor{Actor: "a", Background: true}, false); !errors.Is(err, ErrEditing) {
		t.Fatal("a repair by the same agent waits for its live chat", err)
	}
	c.t = c.t.Add(time.Second)
	if _, ok := l.Of("m"); ok {
		t.Fatal("15 idle minutes end it")
	}
	if err := take(repair, false); err != nil {
		t.Fatal(err)
	}
	if err := take(other, false); err != nil || !slices.Equal(yields, []string{"m"}) {
		t.Fatal(yields, err)
	}
	if err := take(repair, false); !errors.Is(err, ErrEditing) {
		t.Fatal(err)
	}
	if err := take(live, true); err != nil || len(yields) != 1 {
		t.Fatal(yields, err)
	}
	if _, held := l.Of("m"); l.End("m", "b") || !held || !l.End("m", "a") || l.End("m", "") {
		t.Fatal("only its holder, or anybody by name, ends it")
	}
	if err := take(live, false); err != nil {
		t.Fatal(err)
	}
	for range 7 {
		c.t = c.t.Add(10 * time.Minute)
		l.Touch("a")
	}
	if got, ok := l.Of("m"); ok {
		t.Fatal("reading alone holds a module", got)
	}
	if _, ok := NewLeases(c.now).Of("m"); ok {
		t.Fatal("a restart keeps a lease")
	}
}
