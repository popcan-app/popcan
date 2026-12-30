package toolbox_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

func toolText(t *testing.T, e env, c toolbox.Caller, tool, args string) string {
	t.Helper()
	res, err := e.box.Call(t.Context(), c, tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res.Text
}

func TestWorkspaceTools(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	var names []string
	for _, tl := range e.box.List(author) {
		names = append(names, tl.Name)
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "workspace_") }) {
		t.Fatal("the base set stays small", names)
	}
	edit := callJSON(t, e, author, "workspace_edit", `{"files":[{"path":"shared/money.ts","content":"export const rate = 2\n"}],"message":"Rate"}`)
	if len(edit["changed"].([]any)) != 1 || len(edit["problems"].([]any)) != 0 {
		t.Fatal(edit)
	}
	body, _ := json.Marshal(map[string]any{"slug": "calc", "files": []map[string]string{{"path": "index.ts", "content": "import { fn } from \"popcan\"\nimport { rate } from \"../../shared/money\"\nexport const meta = { name: \"Calc\" }\nexport const twice = fn({ why: \"Twice\" }, () => rate * 2)\n"}}})
	if saved := callJSON(t, e, author, "skills_save", string(body)); saved["saved"] != true || slices.ContainsFunc(saved["problems"].([]any), func(p any) bool { return p.(map[string]any)["severity"] == "error" }) {
		t.Fatal("a skill loads shared/ of its own draft", saved)
	}
	if got := toolText(t, e, author, "workspace_tree", `{}`); !strings.Contains(got, "shared/money.ts 22 changed in your draft\n") || !strings.Contains(got, "workflows/calc/index.ts") || !strings.Contains(got, "AGENTS.md ") || !strings.Contains(got, " virtual\n") {
		t.Fatal(got)
	}
	for _, c := range []struct{ dir, has, not string }{
		{"", ".popcan/examples/widget/countdown/ ", ".popcan/examples/widget/countdown/index.tsx"},
		{"", ".popcan/examples/weather/ ", ".popcan/examples/weather/index.ts"},
		{"", ".popcan/types/index.md ", ".popcan/types/traffic.md"},
		{".popcan", ".popcan/examples/services/library/ ", ".popcan/examples/services/library/index.ts"},
		{".popcan/examples/widget/countdown/", ".popcan/examples/widget/countdown/index.tsx ", " files"},
		{".popcan/examples", ".popcan/examples/widget/countdown/index.tsx ", " files"},
		{".popcan/types", ".popcan/types/traffic.md ", " files"},
	} {
		args, _ := json.Marshal(map[string]string{"dir": c.dir})
		if got := toolText(t, e, author, "workspace_tree", string(args)); !strings.Contains(got, c.has) || strings.Contains(got, c.not) {
			t.Errorf("tree of %q:\n%s", c.dir, got)
		}
	}
	if got := toolText(t, e, author, "workspace_read", `{"path":".popcan/types/traffic.md"}`); !strings.Contains(got, "export const traffic") {
		t.Error(got)
	}
	if got := toolText(t, e, author, "workspace_grep", `{"pattern":"rate \\* 2"}`); got != "workflows/calc/index.ts:4: export const twice = fn({ why: \"Twice\" }, () => rate * 2)\n" {
		t.Fatal(got)
	}
	if got := toolText(t, e, author, "workspace_read", `{"path":"AGENTS.md"}`); !strings.Contains(got, "shared/") {
		t.Fatal(got)
	}
	if got := callJSON(t, e, author, "workspace_test", `{}`); len(got["reasons"].([]any)) != 0 || got["modules"].([]any)[0] != "calc" {
		t.Fatal(got)
	}
	dry := callJSON(t, e, author, "skills_dryrun", `{"slug":"calc","function":"twice"}`)
	if dry["result"] != 4.0 {
		t.Fatal(dry)
	}
	applied := callJSON(t, e, author, "workspace_apply", `{"note":"Both"}`)
	if applied["applied"] != true || len(applied["paths"].([]any)) != 2 {
		t.Fatal(applied)
	}
	if run := callJSON(t, e, author, "skills_call", `{"ref":"calc#twice"}`); run["result"] != 4.0 {
		t.Fatal(run)
	}
	if got := callJSON(t, e, author, "workspace_edit", `{"files":[{"path":"shared/money.ts","edits":[{"old":"rate = 2","new":"rate = 3"}]}]}`); len(got["modules"].([]any)) != 1 {
		t.Fatal("the edit says whose code it changes", got)
	}
	if got := toolText(t, e, author, "workspace_edit", `{"discard":true}`); got != "your draft is gone" {
		t.Fatal(got)
	}
	_, err := e.box.Call(ctx, author, "workspace_apply", json.RawMessage(`{}`))
	if !errors.Is(err, skills.ErrNotFound) || !strings.Contains(toolbox.Message(err), "you have no draft") {
		t.Fatal(err)
	}
}

func TestWorkspaceToolsAccess(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	reader := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("skills.read", "skills.run")}
	callJSON(t, e, author, "workspace_edit", `{"files":[{"path":"AGENTS.local.md","content":"Secret plan"}]}`)
	if got := toolText(t, e, reader, "workspace_grep", `{"pattern":"Secret plan"}`); got != "no matches" {
		t.Fatal("drafts are the caller's own", got)
	}
	for _, tool := range []string{"workspace_edit", "workspace_test", "workspace_apply"} {
		if _, err := e.box.Call(ctx, reader, tool, json.RawMessage(`{}`)); !errors.Is(err, toolbox.ErrDenied) {
			t.Errorf("%s: %v", tool, err)
		}
	}
	none := toolbox.Caller{Kind: "token", ID: "n", Can: scopes("devices.read")}
	for _, tool := range []string{"workspace_tree", "workspace_read", "workspace_grep"} {
		if _, err := e.box.Call(ctx, none, tool, json.RawMessage(`{"path":"AGENTS.md","pattern":"x"}`)); !errors.Is(err, toolbox.ErrDenied) {
			t.Errorf("%s: %v", tool, err)
		}
	}
	for _, p := range []string{"../../etc/passwd", "/etc/passwd", ".git/config", "shared/../AGENTS.local.md"} {
		if _, err := e.box.Call(ctx, reader, "workspace_read", json.RawMessage(`{"path":"`+p+`"}`)); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s: %v", p, err)
		}
	}
	_, err := e.box.Call(ctx, author, "workspace_edit", json.RawMessage(`{"files":[{"path":"workflows/calc/index.ts","content":"x"}]}`))
	if msg := toolbox.Message(err); !strings.Contains(msg, "skills_save") || !strings.Contains(msg, "calc") {
		t.Fatal("there is one way to change a skill's files", msg)
	}
	if res := callJSON(t, e, author, "workspace_apply", `{}`); res["review"] != true || res["applied"] != false {
		t.Fatal("instructions wait for the owner", res)
	}
}

func TestSecondEditorIsTold(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	if _, err := e.sk.Save(t.Context(), "calc", scripthost.Files{"index.ts": calcIndex}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	save := json.RawMessage(`{"slug":"calc","files":[{"path":"notes.md","content":"x"}]}`)
	if _, err := e.box.Call(t.Context(), author, "skills_save", save); err != nil {
		t.Fatal(err)
	}
	other := toolbox.Caller{Kind: "token", ID: "tok_9", Can: scopes("skills.draft")}
	_, err := e.box.Call(t.Context(), other, "skills_save", save)
	if !errors.Is(err, workspace.ErrEditing) || !strings.Contains(toolbox.Message(err), "Built-in agent") {
		t.Fatal(toolbox.Message(err))
	}
}

func FuzzWorkspaceRead(f *testing.F) {
	f.Add("AGENTS.md", 1)
	f.Add("shared/../x", 3)
	f.Fuzz(func(t *testing.T, text string, first int) {
		if first < 1 || first > 1<<20 {
			return
		}
		out, next := toolbox.Lines(text, first, 16)
		if len(out) > 16+len("\n[truncated]") || next < 0 || next > 0 && next <= first {
			t.Fatalf("%q from %d: %q, %d", text, first, out, next)
		}
	})
}

func TestWorkspaceCardsShowTheCodeAndTheLines(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	callJSON(t, e, author, "workspace_edit", `{"files":[{"path":"shared/money.ts","content":"export const rate = 2\n"}]}`)
	res, err := e.box.Call(ctx, author, "workspace_edit", json.RawMessage(`{"files":[{"path":"shared/money.ts","edits":[{"old":"rate = 2","new":"rate = 3"}]},{"path":"shared/other.ts","content":"export const x = 1\n"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var diff struct {
		Card struct {
			Files []struct {
				Path, Status, Patch string
				Added, Removed      int
			} `json:"files"`
			Changed int `json:"changed"`
		} `json:"card"`
	}
	if res.Card == nil || res.Card.Name != "diff" || json.Unmarshal(res.Card.Data, &diff) != nil || len(diff.Card.Files) != 2 || diff.Card.Changed != 2 {
		t.Fatalf("%+v", res.Card)
	}
	money := diff.Card.Files[0]
	if money.Path != "shared/money.ts" || money.Status != "added" || !strings.Contains(money.Patch, "+export const rate = 3") || money.Added != 1 {
		t.Fatalf("the card shows the draft against main: %+v", money)
	}
	if strings.Contains(string(res.Card.Brief), "rate = 3") || !strings.Contains(string(res.Card.Brief), `"shared/other.ts"`) {
		t.Fatalf("the brief keeps patches: %s", res.Card.Brief)
	}
	long := strings.Repeat("export const line = 1\n", 3000)
	body, _ := json.Marshal(map[string]any{"files": []map[string]string{{"path": "shared/long.ts", "content": long}}})
	callJSON(t, e, author, "workspace_edit", string(body))
	read, err := e.box.Call(ctx, author, "workspace_read", json.RawMessage(`{"path":"shared/long.ts","line":2}`))
	if err != nil {
		t.Fatal(err)
	}
	var code struct {
		Card struct {
			Path      string `json:"path"`
			Code      string `json:"code"`
			FirstLine int    `json:"firstLine"`
			NextLine  int    `json:"nextLine"`
			Cut       bool   `json:"cut"`
		} `json:"card"`
	}
	if read.Card == nil || read.Card.Name != "code" || json.Unmarshal(read.Card.Data, &code) != nil {
		t.Fatalf("%+v", read.Card)
	}
	if c := code.Card; c.Path != "shared/long.ts" || c.FirstLine != 2 || c.NextLine != 2+strings.Count(c.Code, "\n") || !c.Cut || len(c.Code) > 24<<10 || !strings.HasPrefix(c.Code, "export const line = 1\n") || strings.Contains(c.Code, "truncated") {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(read.Text, "[truncated; nextLine ") {
		t.Fatal(read.Text[len(read.Text)-80:])
	}
	mid := strings.Repeat("export const line = 1\n", 1500)
	body, _ = json.Marshal(map[string]any{"files": []map[string]string{{"path": "shared/mid.ts", "content": mid}}})
	callJSON(t, e, author, "workspace_edit", string(body))
	whole, err := e.box.Call(ctx, author, "workspace_read", json.RawMessage(`{"path":"shared/mid.ts"}`))
	if err != nil {
		t.Fatal(err)
	}
	code.Card.NextLine, code.Card.Cut = 0, false
	if json.Unmarshal(whole.Card.Data, &code) != nil || strings.Contains(whole.Text, "truncated") {
		t.Fatalf("%+v", whole.Card)
	}
	if c := code.Card; !c.Cut || c.NextLine != 1+strings.Count(c.Code, "\n") || len(c.Code) > 24<<10 {
		t.Fatalf("a read that fits the text but not the card says where the card stops: %+v", c)
	}
	if !strings.HasPrefix(string(read.Card.Data), `{"card"`) || strings.Contains(string(read.Card.Data), `"text"`) {
		t.Fatal("the card holds the code once")
	}
}
