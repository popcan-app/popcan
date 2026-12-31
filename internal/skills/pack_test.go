package skills_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/skills"
)

func packOf() map[string]string {
	return map[string]string{
		"workflows/bills/index.ts": `import { fn, db } from "popcan"
export const meta = { name: "Bills", needs: ["mail", "db"] }
export const read = fn({ why: "Read a bill", needs: ["mail", "db"], mutates: true }, () => { db.exec("notes", "CREATE TABLE IF NOT EXISTS n (t TEXT)"); return 1 })
`,
		"workflows/post/index.ts": `import { fn } from "popcan"
export const meta = { name: "Post", needs: ["net", "db:read:bills"], hosts: ["api.water.example"] }
export const pay = fn({ why: "Pay a bill", needs: ["net", "db:read:bills"], risk: ["pays"], mutates: true }, () => 2)
`,
		"workflows/post/post.test.ts": `import { test, expect } from "popcan/test"
import { pay } from "./index"
test("pays", () => expect(pay()).toBe(2))
`,
	}
}

func land(t *testing.T, e env, l skills.PackLanding) skills.PackLanded {
	t.Helper()
	if l.CanHash == "" {
		can, ps, err := e.svc.Can(t.Context(), l.Files)
		if err != nil {
			t.Fatalf("%v %+v", err, ps)
		}
		l.CanHash = can.Hash
	}
	l.Pack, l.Message = "bills", "Install Bills"
	out, err := e.svc.LandPack(t.Context(), owner, l)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCanSaysWhatAPackReachesTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	can, _, err := e.svc.Can(t.Context(), packOf())
	if err != nil {
		t.Fatal(err)
	}
	want := []skills.CanLine{
		{Kind: "pays", What: "post#pay"},
		{Kind: "pair", What: "mail", To: "api.water.example"},
		{Kind: "host", What: "api.water.example"},
		{Kind: "skill", What: "bills"},
		{Kind: "right", What: "db"},
		{Kind: "right", What: "mail"},
		{Kind: "right", What: "net"},
	}
	if !slices.Equal(can.Lines, want) || !slices.Equal(can.Functions, []string{"bills#read", "post#pay"}) || len(can.Hash) != 64 {
		t.Fatalf("%+v", can)
	}
	files := packOf()
	files["workflows/bills/index.ts"] = strings.ReplaceAll(files["workflows/bills/index.ts"], `"mail", "db"`, `"mail", "db", "sms"`)
	if more, _, err := e.svc.Can(t.Context(), files); err != nil || more.Hash == can.Hash {
		t.Fatal(err, "a new right keeps the hash")
	}
	files["workflows/bills/index.ts"] = "export const"
	if _, ps, err := e.svc.Can(t.Context(), files); !errors.Is(err, skills.ErrInvalid) || len(ps) == 0 || ps[0].File != "workflows/bills/index.ts" {
		t.Fatalf("%v %+v", err, ps)
	}
}

func TestAPackLandsWholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	files := packOf()
	can, _, err := e.svc.Can(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	none := func(what string) {
		t.Helper()
		if list, err := e.svc.List(ctx); err != nil || len(list) != 0 {
			t.Fatalf("%s left %d skills (%v)", what, len(list), err)
		}
		if _, err := e.svc.History(ctx, "bills", 5); err == nil {
			if h, _ := e.svc.History(ctx, "bills", 5); len(h) > 0 {
				t.Fatalf("%s left a commit", what)
			}
		}
	}
	for _, c := range []skills.Caller{{Kind: "chat", ID: "c"}, {Kind: "token", ID: "t", Allow: func(string) bool { return true }}, {}} {
		if _, err := e.svc.LandPack(ctx, c, skills.PackLanding{Files: files, CanHash: can.Hash}); !errors.Is(err, skills.ErrDenied) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	none("a refused caller")
	if _, err := e.svc.LandPack(ctx, owner, skills.PackLanding{Files: files, CanHash: strings.Repeat("0", 64)}); !errors.Is(err, skills.ErrChanged) {
		t.Fatal(err)
	}
	none("another hash")
	bad := maps.Clone(files)
	bad["workflows/bills/index.ts"] = "export const"
	if out := land(t, e, skills.PackLanding{Files: bad, CanHash: can.Hash}); out.Commit != "" || len(out.Problems) == 0 {
		t.Fatalf("%+v", out)
	}
	none("a skill that does not load")
	bad = maps.Clone(files)
	bad["workflows/post/post.test.ts"] = strings.Replace(files["workflows/post/post.test.ts"], "toBe(2)", "toBe(3)", 1)
	if out := land(t, e, skills.PackLanding{Files: bad}); out.Commit != "" || len(out.Failed) != 1 || !strings.HasPrefix(out.Failed[0], "workflows/post/") {
		t.Fatalf("%+v", out)
	}
	none("a failed test")
	for _, p := range []string{"AGENTS.md", "shared/a.ts", "tasks/x/task.md", "package.json", "workflows/bills/../../x.ts", "agents/x/AGENT.md"} {
		bad = maps.Clone(files)
		bad[p] = "x"
		if _, err := e.svc.LandPack(ctx, owner, skills.PackLanding{Files: bad, CanHash: can.Hash}); !errors.Is(err, skills.ErrInvalid) {
			t.Fatalf("%s: %v", p, err)
		}
	}
	none("a file of the owner")

	first := land(t, e, skills.PackLanding{Files: files})
	if first.Commit == "" {
		t.Fatalf("%+v", first)
	}
	for _, slug := range []string{"bills", "post"} {
		sk, err := e.svc.Get(ctx, slug)
		if err != nil || len(sk.Functions) != 1 || sk.Functions[0].Status != skills.StatusApproved {
			t.Fatalf("%v %+v", err, sk)
		}
	}
	if _, err := e.svc.Revoke(ctx, "bills", "read"); err != nil {
		t.Fatal(err)
	}
	again := land(t, e, skills.PackLanding{Files: files})
	if sk, err := e.svc.Get(ctx, "bills"); err != nil || again.Commit != first.Commit || sk.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("%v %+v %+v", err, again, sk)
	}

	less := maps.Clone(files)
	delete(less, "workflows/post/index.ts")
	delete(less, "workflows/post/post.test.ts")
	if out := land(t, e, skills.PackLanding{Files: less, Delete: []string{"workflows/post/index.ts", "workflows/post/post.test.ts"}}); out.Commit == "" {
		t.Fatalf("%+v", out)
	}
	if _, err := e.svc.Get(ctx, "post"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	if out := land(t, e, skills.PackLanding{Delete: []string{"workflows/bills/index.ts"}}); out.Commit == "" {
		t.Fatalf("%+v", out)
	}
	if list, err := e.svc.List(ctx); err != nil || len(list) != 0 {
		t.Fatal(err, list)
	}
}

func TestFreshSetsTheOwnDataAside(t *testing.T) {
	t.Parallel()
	storage := skillfiles.New(t.TempDir(), skillfiles.Limits{Bytes: 1 << 20, Files: 10, Total: 1 << 20})
	e := newEnvWith(t, func(d *skills.Deps) { d.Storage = storage })
	ctx := t.Context()
	files := packOf()
	delete(files, "workflows/post/index.ts")
	delete(files, "workflows/post/post.test.ts")
	own := map[string]string{"index.ts": strings.Replace(files["workflows/bills/index.ts"], "return 1", `artifacts.text("note", "mine"); return 7`, 1)}
	own["index.ts"] = strings.NewReplacer(`{ fn, db }`, `{ fn, db, artifacts }`, `"mail", "db"`, `"mail", "db", "artifacts"`).Replace(own["index.ts"])
	if _, err := e.svc.Save(ctx, "bills", own, "Mine", "Owner"); err != nil {
		t.Fatal(err)
	}
	mine, before := agentdata.Owner{Kind: "skill", ID: "bills"}, agentdata.Owner{Kind: "skill", ID: "bills-before"}
	if _, err := e.svc.Call(ctx, owner, "bills#read", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Write("bills", "a.txt", []byte("mine"), false); err != nil {
		t.Fatal(err)
	}
	if list, err := e.svc.ListArtifacts(ctx, "bills"); err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	bad := maps.Clone(files)
	bad["workflows/bills/index.ts"] = "export const"
	land(t, e, skills.PackLanding{Files: bad, Fresh: true, CanHash: strings.Repeat("0", 64)})
	if n, err := e.data.Size(mine); err != nil || n == 0 {
		t.Fatal("a landing that failed took the data", err)
	}
	if out := land(t, e, skills.PackLanding{Files: files, Fresh: true}); out.Commit == "" {
		t.Fatalf("%+v", out)
	}
	if n, err := e.data.Size(mine); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if n, err := e.data.Size(before); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if b, _, err := storage.Read("bills-before", "a.txt", 0, 10); err != nil || string(b) != "mine" {
		t.Fatal(err, string(b))
	}
	if list, err := e.svc.ListArtifacts(ctx, "bills"); err != nil || len(list) != 0 {
		t.Fatal(err, list)
	}
	if _, err := storage.Stat("bills", "a.txt"); err == nil {
		t.Fatal("the files stayed")
	}
}

func TestALandingThatWasCutLeavesNoSettingsOfTheSkillBefore(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	files := map[string]string{}
	for p, src := range orders {
		files["workflows/orders/"+p] = src
	}
	shop := func() any {
		t.Helper()
		list, err := e.svc.Settings(ctx, "orders")
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if x.Name == "shop" {
				return x.Value
			}
		}
		t.Fatalf("%+v", list)
		return nil
	}
	land(t, e, skills.PackLanding{Files: files})
	if err := e.svc.SetSettings(ctx, "orders", map[string]any{"shop": "Birch"}); err != nil {
		t.Fatal(err)
	}
	if land(t, e, skills.PackLanding{Files: files, Fresh: true}); shop() != "Birch" {
		t.Fatal("a skill that was the same all along lost its settings")
	}
	if land(t, e, skills.PackLanding{Files: files, Fresh: true, Replaced: []string{"orders"}}); shop() != "Maple" {
		t.Fatal(shop())
	}
}

func TestThePackAsItWasInstalledIsKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.PackBase(ctx, "bills"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	for _, files := range []map[string]string{{"pack.yaml": "id: bills\n", "files/workflows/bills/index.ts": "1"}, {"pack.yaml": "id: bills\nversion: 2\n"}} {
		if err := e.svc.SetPackBase(ctx, "bills", files); err != nil {
			t.Fatal(err)
		}
		if got, err := e.svc.PackBase(ctx, "bills"); err != nil || !maps.Equal(got, files) {
			t.Fatal(err, got)
		}
	}
	if err := e.svc.SetPackBase(ctx, "../x", map[string]string{"a": "b"}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal(err)
	}
	if err := e.svc.SetPackBase(ctx, "bills", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PackBase(ctx, "bills"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAPausedPackStopsAllButTheOwner(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	land(t, e, skills.PackLanding{Files: packOf()})
	task := skills.Caller{Kind: "task", ID: "tsk"}
	if _, err := e.svc.Authorize(ctx, task, "bills", "read"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.PausePack(ctx, []string{"bills", "post"}, "It sent bills to nobody knows whom."); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Authorize(ctx, task, "bills", "read")
	if ame, ok := errors.AsType[*skills.AppMissingError](err); !ok || !ame.Paused || !strings.Contains(ame.Message, "nobody knows whom") {
		t.Fatal(err)
	}
	if _, err := e.svc.Authorize(ctx, owner, "bills", "read"); err != nil {
		t.Fatal(err)
	}
	if sk, err := e.svc.Get(ctx, "post"); err != nil || sk.Paused == "" || e.svc.Paused(ctx)["post"] != skills.StatePaused || !e.svc.PausedRef(ctx, "post#pay") {
		t.Fatalf("%v %+v", err, sk)
	}
	if err := e.svc.PausePack(ctx, []string{"bills", "post"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authorize(ctx, task, "bills", "read"); err != nil {
		t.Fatal(err)
	}
}

func TestTheReviewNamesThePack(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	land(t, e, skills.PackLanding{Files: packOf()})
	if rv, err := e.svc.Review(ctx, "bills"); err != nil || rv.Origin != nil {
		t.Fatalf("%v %+v", err, rv.Origin)
	}
	e.svc.SetPackOrigin(func(_ context.Context, slug string) (skills.PackOrigin, bool) {
		return skills.PackOrigin{Pack: "bills", SourceName: "Community", Version: 2}, slug == "bills"
	})
	if rv, err := e.svc.Review(ctx, "bills"); err != nil || rv.Origin == nil || rv.Origin.Version != 2 {
		t.Fatalf("%v %+v", err, rv.Origin)
	}
	if rv, err := e.svc.Review(ctx, "post"); err != nil || rv.Origin != nil {
		t.Fatalf("%v %+v", err, rv.Origin)
	}
}
