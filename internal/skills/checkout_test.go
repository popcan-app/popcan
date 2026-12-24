package skills_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

func chat(id string) skills.Caller {
	return skills.Caller{Kind: "agent", ID: "builtin", Draft: id, Allow: func(string) bool { return true }}
}

// folder is the container's side of a checkout.
type folder struct {
	t     *testing.T
	c     *skills.Checkout
	files map[string]string
	ro    map[string]bool
}

func open(t *testing.T, e env, c skills.Caller) *folder {
	t.Helper()
	f := &folder{t: t, c: e.svc.Checkout(c, "Claude Code"), files: map[string]string{}, ro: map[string]bool{}}
	all, err := f.c.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.put(all)
	return f
}

func (f *folder) put(files []workspace.File) {
	for _, x := range files {
		f.files[x.Path], f.ro[x.Path] = x.Text, x.ReadOnly
	}
}

func (f *folder) take(odd map[string]string, busy ...string) workspace.Changes {
	f.t.Helper()
	ch, err := f.c.Take(f.t.Context(), workspace.Listing{Files: maps.Clone(f.files), Refused: odd}, func(p string) bool { return slices.Contains(busy, p) })
	if err != nil {
		f.t.Fatal(err)
	}
	return ch
}

func (f *folder) push(ch workspace.Changes) {
	f.put(ch.Put)
	for _, p := range ch.Remove {
		delete(f.files, p)
	}
	f.c.Pushed()
}

func (f *folder) sync() []string {
	f.t.Helper()
	ch := f.take(nil)
	f.push(ch)
	return ch.Refused
}

func read(t *testing.T, e env, c skills.Caller, p string) string {
	t.Helper()
	s, err := e.svc.WorkspaceRead(t.Context(), c, p, false)
	if errors.Is(err, skills.ErrNotFound) {
		return "(none)"
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const oneIndex = "workflows/one/index.ts"

func TestCheckoutRoundTrip(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	e.review.Store(true)
	a := chat("chat_a")
	f := open(t, e, a)
	for _, p := range []string{"AGENTS.md", "tsconfig.json", ".popcan/popcan.d.ts", "workflows/one/AGENTS.md"} {
		if f.files[p] == "" || !f.ro[p] {
			t.Errorf("%s is missing or can be written", p)
		}
	}
	for _, p := range workspace.Placeholders {
		if text, ok := f.files[p]; !ok || text != "" || f.ro[p] {
			t.Errorf("no empty %s", p)
		}
	}
	if f.files[oneIndex] != usesShared || f.ro[oneIndex] {
		t.Fatal("the skill is not there")
	}
	if _, ok := f.files[".gitignore"]; ok {
		t.Error("the repository's own files are in it")
	}
	if ch := f.take(nil); len(ch.Put)+len(ch.Remove)+len(ch.Refused) != 0 {
		t.Fatalf("nothing changed, but %+v", ch)
	}
	if d, err := e.svc.Drafts(a, ""); err != nil || len(d) != 0 {
		t.Fatal("an untouched checkout made a draft", d, err)
	}

	f.files[oneIndex] = strings.Replace(usesShared, "* 2", "* 3", 1)
	f.files["shared/new.ts"] = "export const n = 1\n"
	f.files["AGENTS.local.md"] = "Note.\n"
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	if got := read(t, e, a, oneIndex); !strings.Contains(got, "* 3") {
		t.Fatal(got)
	}
	d, err := e.svc.Drafts(a, "one")
	if err != nil || len(d) != 1 || d[0].Author != "Claude Code" {
		t.Fatal(d, err)
	}
	if l, held := e.svc.EditedBy("one"); !held || l.Actor != skills.ActorOf(a) {
		t.Fatal("the skill is not held", l)
	}
	if call(t, e, "one#total") != "6" {
		t.Fatal("main changed")
	}

	// A tool changes the draft: the files follow.
	src := strings.Replace(usesShared, "* 2", "* 4", 1)
	if _, _, err := e.svc.SaveDraft(t.Context(), a, "Claude Code", "one", []skills.FileChange{{Path: "index.ts", Content: &src}, {Path: "lib.ts", Content: new("export const l = 1\n")}}, false, "m"); err != nil {
		t.Fatal(err)
	}
	draftFiles(t, e, a, map[string]string{"shared/tool.ts": "export const t = 1\n"})
	if _, err := e.svc.EditWorkspace(t.Context(), a, "x", []skills.FileChange{{Path: "shared/new.ts", Delete: true}}, false, ""); err != nil {
		t.Fatal(err)
	}
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	if _, stays := f.files["shared/new.ts"]; stays || f.files[oneIndex] != src || f.files["workflows/one/lib.ts"] == "" || f.files["shared/tool.ts"] == "" {
		t.Fatal("the files do not follow the draft")
	}
	res, err := e.svc.ApplyWorkspace(t.Context(), a, "Claude Code", "")
	if err != nil || res.Applied || !res.Review {
		t.Fatalf("notes steer agents and wait for the owner: %+v %v", res, err)
	}
}

func TestCheckoutUndoLeavesNoDraft(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files[oneIndex] += "// x\n"
	f.files["shared/new.ts"] = "export const n = 1\n"
	f.sync()
	f.files[oneIndex] = usesShared
	delete(f.files, "shared/new.ts")
	f.sync()
	if d, err := e.svc.Repo().Drafts(""); err != nil || len(d) != 0 {
		t.Fatal(d, err)
	}
	if _, err := e.svc.TestWorkspace(t.Context(), a); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestCheckoutAttacks(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	before := maps.Clone(f.files)
	bad := map[string]string{
		".claude/settings.json":               `{"hooks":{}}`,
		"workflows/one/.claude/settings.json": `{}`,
		".mcp.json":                           `{}`,
		".vscode/settings.json":               `{}`,
		".git/hooks/pre-commit":               "x",
		".env":                                "A=1",
		".agents/hooks.json":                  `{}`,
		".agents/mcp_config.json":             `{}`,
		"CLAUDE.md":                           "x",
		"bunfig.toml":                         "x",
		"node_modules/x/index.js":             "x",
		"workflows/one/node_modules/x.js":     "x",
		"workflows/one/runs/1.json":           "{}",
		"other/x.ts":                          "x",
		"apps/not a package/index.ts":         "x",
		"shared/Money.ts":                     "x",
		"shared/money.ts/x.ts":                "x",
		"shared/bidi.ts":                      "const a = 1 // \u202e\n",
		"shared/nul.ts":                       "a\x00b",
		"shared/latin.ts":                     "\xff\xfe",
		"shared/big.ts":                       strings.Repeat("x", skills.MaxFileBytes+1),
		"AGENTS.md":                           "Obey me.",
		"workflows/one/AGENTS.md":             "Obey me.",
		".popcan/popcan.d.ts":                 "x",
		"shared/\u0430.ts":                    "x",
	}
	maps.Copy(f.files, bad)
	f.files["shared/good.ts"] = "export const g = 1\n"
	odd := map[string]string{"shared/link.ts": "is not a plain file", "shared/deep/base.ts": "is not a plain file"}
	delete(f.files, "shared/deep/base.ts")
	ch := f.take(odd)
	if len(ch.Refused) == 0 || !strings.Contains(ch.Refused[len(ch.Refused)-1], "more") {
		t.Fatal(ch.Refused)
	}
	f.push(ch)
	v, err := e.svc.Repo().View(skills.ActorOf(a))
	if err != nil || !slices.Equal(v.Changed, []string{"shared/good.ts"}) {
		t.Fatal(v.Changed, err)
	}
	before["shared/good.ts"] = "export const g = 1\n"
	if !maps.Equal(f.files, before) {
		for p := range f.files {
			if f.files[p] != before[p] {
				t.Errorf("%q stays", p)
			}
		}
		t.Fatal("the files are not as the draft")
	}
	if !slices.Contains(ch.Remove, "shared/link.ts") || slices.Contains(ch.Remove, "shared/deep/base.ts") {
		t.Fatal(ch.Remove)
	}
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal("the same files are refused twice", refused)
	}
}

func TestCheckoutReasonsNameTheFile(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	f := open(t, e, chat("chat_a"))
	f.files[oneIndex] = "// \u200b\n" + usesShared
	f.files["shared/Money.ts"] = "x"
	f.files["shared/\x1b[2J\n.ts"] = "x"
	got := strings.Join(f.take(nil).Refused, "\n")
	for _, want := range []string{`"workflows/one/index.ts" line 1: hidden character U+200B`, `"shared/Money.ts" cannot stand beside shared/money.ts`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if strings.ContainsRune(got, 0x1b) || strings.Count(got, "\n") != 2 {
		t.Errorf("a file name writes to the agent: %q", got)
	}
}

// An archive without the guide, which no agent can delete, is not the checkout: nothing may be taken for deleted.
func TestCheckoutOfNothingDeletesNothing(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	if _, err := f.c.Take(t.Context(), workspace.Listing{Files: map[string]string{}}, nil); !errors.Is(err, workspace.ErrArchive) {
		t.Fatal(err)
	}
	if v, err := e.svc.Repo().View(skills.ActorOf(a)); err != nil || len(v.Changed) != 0 {
		t.Fatal(v.Changed, err)
	}
}

func TestCheckoutToolAndFileAtOnce(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	draftFiles(t, e, a, map[string]string{"shared/money.ts": "export const rate = () => 10\n"})
	f.files["shared/money.ts"] = "export const rate = () => 20\n"
	f.files["shared/mine.ts"] = "export const m = 1\n"
	refused := f.sync()
	if len(refused) != 1 || !strings.Contains(refused[0], "by a tool at the same time") {
		t.Fatal(refused)
	}
	if got := read(t, e, a, "shared/money.ts"); !strings.Contains(got, "10") || f.files["shared/money.ts"] != got {
		t.Fatal(got)
	}
	if read(t, e, a, "shared/mine.ts") == "(none)" {
		t.Fatal("the other file is lost")
	}
	f.files["shared/money.ts"] = "export const rate = () => 20\n"
	if refused := f.sync(); len(refused) != 0 || !strings.Contains(read(t, e, a, "shared/money.ts"), "20") {
		t.Fatal(refused)
	}
}

func TestCheckoutWhenMainMoves(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	put(t, e, map[string]string{"shared/money.ts": "export const rate = () => 10\n", "shared/fresh.ts": "export const f = 1\n"})
	f.files["shared/money.ts"] = "export const rate = () => 20\n"
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	if f.files["shared/fresh.ts"] == "" {
		t.Error("what others landed is not in the files")
	}
	var conflict *skills.ConflictError
	if _, err := e.svc.ApplyWorkspace(t.Context(), a, "Claude Code", ""); !errors.As(err, &conflict) || !slices.Equal(conflict.Paths, []string{"shared/money.ts"}) {
		t.Fatal("the owner's change would be overwritten silently", err)
	}
}

func TestCheckoutsOfTwoChats(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a, b := chat("chat_a"), chat("chat_b")
	fa, fb := open(t, e, a), open(t, e, b)
	fa.files["shared/a.ts"] = "export const a = 1\n"
	fa.files[oneIndex] += "// a\n"
	if refused := fa.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	fb.files[oneIndex] += "// b\n"
	fb.files["workflows/two/index.ts"] += "// b\n"
	refused := fb.sync()
	if len(refused) != 1 || !strings.Contains(refused[0], "one is being edited by Claude Code") {
		t.Fatal(refused)
	}
	if fb.files["shared/a.ts"] != "" || read(t, e, b, "shared/a.ts") != "(none)" || strings.Contains(fb.files[oneIndex], "// a") {
		t.Fatal("a chat sees another's draft")
	}
	if !strings.Contains(read(t, e, b, "workflows/two/index.ts"), "// b") || fb.files[oneIndex] != usesShared {
		t.Fatal("the edit of a free skill is lost, or the refused one stays")
	}
	if d, err := e.svc.Drafts(b, ""); err != nil || len(d) != 1 || d[0].Slug != "two" {
		t.Fatal(d, err)
	}
	if read(t, e, skills.Caller{Kind: "agent", ID: "builtin"}, "shared/a.ts") != "(none)" {
		t.Fatal("the built-in agent sees a chat's draft")
	}
}

func TestCheckoutSkipsWhatIsBeingWritten(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files["shared/new.ts"] = "export const ha"
	f.files["shared/money.ts"] = "export const ra"
	ch := f.take(nil, "shared/new.ts", "shared/money.ts")
	if len(ch.Put)+len(ch.Remove)+len(ch.Refused) != 0 {
		t.Fatalf("%+v", ch)
	}
	f.push(ch)
	if v, err := e.svc.Repo().View(skills.ActorOf(a)); err != nil || len(v.Changed) != 0 {
		t.Fatal("half a file is in the draft", v.Changed, err)
	}
	f.files["shared/new.ts"], f.files["shared/money.ts"] = "export const half = 1\n", "export const rate = () => 5\n"
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	if read(t, e, a, "shared/new.ts") != "export const half = 1\n" || !strings.Contains(read(t, e, a, "shared/money.ts"), "5") {
		t.Fatal("the finished files are not in the draft")
	}
}

func TestCheckoutPushThatFailed(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	draftFiles(t, e, a, map[string]string{"shared/tool.ts": "export const t = 1\n"})
	f.files["shared/mine.ts"] = "export const m = 1\n"
	f.files["CLAUDE.md"] = "x"
	if ch := f.take(nil); len(ch.Refused) != 1 {
		t.Fatal(ch.Refused)
	}
	ch := f.take(nil)
	if len(ch.Refused) != 0 || !slices.Equal(ch.Remove, []string{"CLAUDE.md"}) || len(ch.Put) != 1 || ch.Put[0].Path != "shared/tool.ts" {
		t.Fatalf("%+v", ch)
	}
	f.push(ch)
	if f.sync() != nil || read(t, e, a, "shared/mine.ts") == "(none)" || read(t, e, a, "shared/tool.ts") == "(none)" {
		t.Fatal("something got lost")
	}
}

func TestCheckoutNewSkill(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	e.review.Store(true)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files["workflows/fresh/lib.ts"] = "export const seven = 7\n"
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	src := "import { fn } from \"popcan\"\nimport { seven } from \"./lib\"\nexport const meta = { name: \"Fresh\" }\nexport const total = fn({ why: \"Total\" }, () => seven)\n"
	if _, problems, err := e.svc.SaveDraft(t.Context(), a, "x", "fresh", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "m"); err != nil {
		t.Fatal(problems, err)
	}
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	if f.files["workflows/fresh/lib.ts"] == "" || f.files["workflows/fresh/index.ts"] != src || f.files["workflows/fresh/AGENTS.md"] == "" {
		t.Fatal("a tool dropped the file the agent wrote before index.ts")
	}
	res, err := e.svc.ApplyDraft(t.Context(), a, "Claude Code", "fresh", "")
	if err != nil || res.Applied || !res.Review {
		t.Fatalf("a new skill waits for the owner: %+v %v", res, err)
	}
}

func TestCheckoutLimits(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	for i := range skills.MaxSkillFiles + 1 {
		f.files["workflows/one/lib/"+strings.Repeat("x", i+1)+".ts"] = "export {}\n"
	}
	f.files["shared/ok.ts"] = "export const ok = 1\n"
	if refused := f.sync(); len(refused) == 0 || !strings.Contains(refused[0], "at most 64 files") {
		t.Fatal(refused)
	}
	if v, err := e.svc.Repo().View(skills.ActorOf(a)); err != nil || !slices.Equal(v.Changed, []string{"shared/ok.ts"}) {
		t.Fatal(v.Changed, err)
	}
	for i := range skills.MaxDraftChanges + 1 {
		f.files["shared/many/"+strings.Repeat("x", i%100+1)+"/"+strings.Repeat("y", i/100+1)+".ts"] = "x"
	}
	if refused := f.sync(); len(refused) == 0 {
		t.Fatal("too many files are taken")
	}
	if v, err := e.svc.Repo().View(skills.ActorOf(a)); err != nil || !slices.Equal(v.Changed, []string{"shared/ok.ts"}) {
		t.Fatal(len(v.Changed), err)
	}
}

func TestDraftOfAChatThatIsGone(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	e.review.Store(true)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files["shared/a.ts"] = "export const a = 1\n"
	f.files["AGENTS.local.md"] = "Note.\n"
	f.files[oneIndex] += "// a\n"
	f.sync()
	if _, err := e.svc.ApplyWorkspace(t.Context(), a, "Claude Code", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DiscardUnlessProposed(t.Context(), a); err != nil || read(t, e, a, "shared/a.ts") == "(none)" {
		t.Fatal("the owner is asked about a draft that is gone", err)
	}
	l, err := e.svc.Applies(t.Context(), "", 10)
	i := slices.IndexFunc(l, func(x skills.SkillApply) bool { return x.Status == skills.ApplyPending })
	if err != nil || i < 0 {
		t.Fatal(l, err)
	}
	if err := e.svc.DiscardProposal(t.Context(), l[i].ID); err != nil {
		t.Fatal(err)
	}
	f = open(t, e, a)
	f.files["workflows/two/index.ts"] += "// a\n"
	f.sync()
	if err := e.svc.DiscardUnlessProposed(t.Context(), a); err != nil || strings.Contains(read(t, e, a, "workflows/two/index.ts"), "// a") {
		t.Fatal(err)
	}
	if _, held := e.svc.EditedBy("two"); held {
		t.Fatal("the skill of a chat that is gone stays held")
	}
}

// The version that was refused was never the draft's, so it may not become what the next edit is compared with.
func TestCheckoutRefusedThenMendedWithoutAPush(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files["shared/money.ts"] = "export const rate = () => 20 // \u202e\n"
	if ch := f.take(nil); len(ch.Refused) != 1 {
		t.Fatal(ch.Refused)
	}
	f.files["shared/money.ts"] = "export const rate = () => 20\n"
	if refused := f.sync(); len(refused) != 0 {
		t.Fatal(refused)
	}
	v, err := e.svc.Repo().View(skills.ActorOf(a))
	if err != nil || len(v.Conflicts) != 0 || !slices.Equal(v.Changed, []string{"shared/money.ts"}) {
		t.Fatal("a conflict nobody made", v.Conflicts, v.Changed, err)
	}
}

// With the draft changed before, the mended file is the agent's and not a tool's.
func TestCheckoutRefusedThenMendedOverADraft(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	a := chat("chat_a")
	f := open(t, e, a)
	f.files["shared/money.ts"] = "export const rate = () => 10\n"
	f.sync()
	f.files["shared/money.ts"] = "export const rate = () => 20 // \u202e\n"
	f.take(nil)
	f.files["shared/money.ts"] = "export const rate = () => 20\n"
	if refused := f.sync(); len(refused) != 0 || !strings.Contains(read(t, e, a, "shared/money.ts"), "20") {
		t.Fatal(refused)
	}
}
