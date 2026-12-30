package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

var settled = scripthost.Files{
	"index.ts": `import { fn, defineWidget } from "popcan"
import { settings } from "./settings"
export const meta = { name: "Bills", needs: ["mail", "widgets", "db"] }
export const read = fn({ why: "Read a bill", needs: ["mail"] }, () => [settings.get("sender"), settings.get("days")])
export { settings } from "./settings"
`,
	"settings.ts": `import { defineSettings } from "popcan"
export const settings = defineSettings({
  sender: { label: "Sender of the bills", default: "", needed: true },
  words: { label: "Words", default: ["bill"] },
  days: { label: "Days", default: 3 },
})
`,
	"tasks.ts": `import { hooks } from "popcan"
import { settings } from "./settings"
export const bills = hooks.onMail({ run: "read", from: settings.ref("sender"), words: settings.ref("words") })
`,
	"read.test.ts": `import { test, expect } from "popcan/test"
import { settings } from "./settings"
test("reads", () => expect([settings.get("sender"), settings.get("days")]).toEqual(["@water.example", 3]))
`,
	"fixtures/settings.json": `{"sender":"@water.example"}`,
}

func billsHook(t *testing.T, svc *skills.Service) (from []string, waits bool) {
	t.Helper()
	all, err := svc.InForce(t.Context())
	if err != nil || len(all["bills"].Hooks) != 1 {
		t.Fatalf("%v %+v", err, all)
	}
	h := all["bills"].Hooks[0]
	return h.From, h.Waits()
}

func TestSettingsAreValuesAndNotCode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	var told int
	e.svc.OnCode(func(string) { told++ })
	if _, err := e.svc.Save(ctx, "bills", settled, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	if run, err := e.svc.Test(ctx, "bills"); err != nil || run.Error != "" || len(run.Results) != 1 || !run.Results[0].OK {
		t.Fatalf("%v %+v", err, run)
	}
	if ps := mustProblems(t, e, settled); len(ps) > 0 {
		t.Fatalf("%+v", ps)
	}
	was := approveAll(t, e.svc, "bills")
	if from, waits := billsHook(t, e.svc); len(from) > 0 || !waits {
		t.Fatalf("a hook with an empty setting is on: %v", from)
	}
	if words := strings.Join(was.Meta.Declared.Words(), "\n"); !strings.Contains(words, "from whom the setting sender names with the words of the setting words") {
		t.Fatal(words)
	}
	told = 0
	if err := e.svc.SetSettings(ctx, "bills", map[string]any{"sender": "@Shop.example", "days": 9.0}); err != nil {
		t.Fatal(err)
	}
	if told != 1 {
		t.Fatalf("told %d times", told)
	}
	if from, waits := billsHook(t, e.svc); waits || !slices.Equal(from, []string{"@Shop.example"}) {
		t.Fatalf("%v %v", from, waits)
	}
	now, err := e.svc.Get(ctx, "bills")
	if err != nil || now.TreeHash != was.TreeHash || now.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("a setting changed the code or its approval: %v %+v", err, now)
	}
	out, err := e.svc.Call(ctx, skills.Caller{Kind: "task", ID: "t"}, "bills#read", nil, skills.Hooks{})
	if err != nil || string(out) != `["@Shop.example",9]` {
		t.Fatalf("%s %v", out, err)
	}
	all, err := e.svc.Settings(ctx, "bills")
	if err != nil || len(all) != 3 || !all[0].Needed || !all[0].Changed || all[1].Changed || all[2].Value != 9.0 || all[2].Default != 3.0 {
		t.Fatalf("%v %+v", err, all)
	}
	for name, bad := range map[string]map[string]any{
		"no address": {"sender": "Shop"}, "a kind": {"days": "3"}, "an unknown one": {"x": 1.0},
		"a secret":       {"sender": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlc2lnbmF0dXJl"},
		"one bad of two": {"days": 1.0, "words": []any{"a"}},
	} {
		if err := e.svc.SetSettings(ctx, "bills", bad); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if all, _ := e.svc.Settings(ctx, "bills"); all[2].Value != 9.0 {
		t.Fatal("half of a refused change was kept")
	}
	if err := e.svc.SetSettings(ctx, "bills", map[string]any{"sender": nil}); err != nil {
		t.Fatal(err)
	}
	if _, waits := billsHook(t, e.svc); !waits {
		t.Fatal("the hook is on without its setting")
	}
}

func mustProblems(t *testing.T, e env, files scripthost.Files) []skills.CodeProblem {
	t.Helper()
	_, _, ps, err := e.svc.CheckProblems(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func TestASettingThatWentAwayIsKeptForAMonth(t *testing.T) {
	t.Parallel()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	at := clock()
	now := func() time.Time { return at }
	svc := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{}, now)
	save := func(src string) {
		t.Helper()
		files := scripthost.Files{"index.ts": "import { fn } from \"popcan\"\nexport const meta = { name: \"A\" }\nexport const go = fn(() => 1)\n", "settings.ts": "import { defineSettings } from \"popcan\"\nexport const settings = defineSettings({ " + src + " })\n"}
		if _, err := svc.Save(t.Context(), "a", files, "Save", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	value := func() any {
		t.Helper()
		all, err := svc.Settings(t.Context(), "a")
		if err != nil {
			t.Fatal(err)
		}
		return all[0].Value
	}
	const shop, other = `shop: { label: "Shop", default: "" }`, `city: { label: "City", default: "" }`
	save(shop)
	if err := svc.SetSettings(t.Context(), "a", map[string]any{"shop": "Corner"}); err != nil {
		t.Fatal(err)
	}
	save(other)
	at = at.Add(29 * 24 * time.Hour)
	if save(shop); value() != "Corner" {
		t.Fatalf("lost within a month: %v", value())
	}
	if save(`shop: { label: "Shop", default: 2 }`); value() != 2.0 {
		t.Fatalf("a text answers for a number: %v", value())
	}
	save(other)
	at = at.Add(31 * 24 * time.Hour)
	save(other + ", " + `street: { label: "Street", default: "" }`)
	if save(shop); value() != "" {
		t.Fatalf("kept for more than a month: %v", value())
	}
}

func TestWrongSettingsAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, c := range map[string]struct{ settings, tasks, want string }{
		"a secret":     {`{ password: { label: "Password of the shop", default: "" } }`, "", "stash.ts"},
		"two lines":    {`{ a: { label: "A\nB", default: "" } }`, "", "one short line"},
		"no default":   {`{ a: { label: "A" } }`, "", "default of a"},
		"a plain mark": {`{ a: { label: "A", default: "" } }`, `hooks.onMail({ run: "go", from: { __setting: "b" } })`, "does not have"},
		"an app":       {`{ a: { label: "A", default: "" } }`, `hooks.onMail({ run: "go", from: { __setting: "a", x: 1 } })`, "settings.ref"},
	} {
		files := scripthost.Files{"index.ts": "import { fn } from \"popcan\"\nexport const meta = { name: \"A\" }\nexport const go = fn({ why: \"Go\", needs: [\"mail\"] }, () => 1)\n", "settings.ts": "import { defineSettings } from \"popcan\"\nexport const settings = defineSettings(" + c.settings + ")\n"}
		if c.tasks != "" {
			files["tasks.ts"] = "import { hooks } from \"popcan\"\nexport const h = " + c.tasks + "\n"
		}
		_, _, ps, err := e.svc.CheckProblems(t.Context(), files)
		if !strings.Contains(textOf(ps, err), c.want) {
			t.Errorf("%s: %v %+v", name, err, ps)
		}
	}
}
