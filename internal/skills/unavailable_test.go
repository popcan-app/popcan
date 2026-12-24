package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

// outage is an engine that can be away: the first allow calls still work.
type outage struct {
	scripthost.Engine
	down  atomic.Bool
	allow atomic.Int32
	calls atomic.Int32
}

func (o *outage) away() bool { o.calls.Add(1); return o.down.Load() && o.allow.Add(-1) < 0 }

func (o *outage) Describe(ctx context.Context, files scripthost.Files, entry string, env scripthost.Env) (scripthost.Description, error) {
	if o.away() {
		return scripthost.Description{}, scripthost.ErrUnavailable
	}
	return o.Engine.Describe(ctx, files, entry, env)
}

func (o *outage) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	if o.away() {
		return nil, scripthost.ErrUnavailable
	}
	return o.Engine.Call(ctx, files, entry, fn, params, mutates, env)
}

func (o *outage) Test(ctx context.Context, files scripthost.Files, testFile string, env scripthost.Env) ([]scripthost.TestOutcome, error) {
	if o.away() {
		return nil, scripthost.ErrUnavailable
	}
	return o.Engine.Test(ctx, files, testFile, env)
}

func (o *outage) Checks(ctx context.Context, files scripthost.Files) ([]scripthost.Check, error) {
	if o.away() {
		return nil, scripthost.ErrUnavailable
	}
	return o.Engine.Checks(ctx, files)
}

func outageOn(t *testing.T) (*skills.Service, *skills.Repo, *store.Store, *outage) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	o := &outage{Engine: runnertest.New(t)}
	repo := skills.MemoryRepo(clock)
	return skills.New(repo, st.Q, o, skills.Deps{}, clock), repo, st, o
}

const pingSrc = `import { fn } from "popcan"
export const meta = { name: "Ping" }
export const ping = fn({ why: "Ping" }, () => 1)
`

func TestSyncKeepsASkillWhileScriptsAreAway(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, _, o := outageOn(t)
	before, err := svc.Save(ctx, "demo", scripthost.Files{"index.ts": pingSrc}, "first", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Save("demo", scripthost.Files{"index.ts": pingSrc + `export const pong = fn({ why: "Pong" }, () => 2)`}, "second", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Save("fresh", scripthost.Files{"index.ts": pingSrc}, "new", "Owner"); err != nil {
		t.Fatal(err)
	}
	o.down.Store(true)
	for range 2 {
		if err := svc.Sync(ctx); !errors.Is(err, scripthost.ErrUnavailable) {
			t.Errorf("sync: %v", err)
		}
		if sk, err := svc.Get(ctx, "demo"); err != nil || sk.TreeHash != before.TreeHash || sk.Meta.Name != "Ping" || len(sk.Functions) != 1 {
			t.Fatalf("the skill was stored without being read: %+v %v", sk, err)
		}
		if sk, err := svc.Get(ctx, "fresh"); !errors.Is(err, skills.ErrNotFound) {
			t.Fatalf("a new skill was stored without being read: %+v %v", sk, err)
		}
	}
	for _, ref := range []string{"demo#ping", "fresh#ping"} {
		if _, err := svc.Call(ctx, owner, ref, nil, skills.Hooks{}); !errors.Is(err, scripthost.ErrUnavailable) || !strings.Contains(err.Error(), "scripts are starting") {
			t.Fatalf("%s: %v", ref, err)
		}
	}
	o.down.Store(false)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if err := svc.Sync(stopped); err == nil {
		t.Fatal("a sync that was stopped says it is done")
	}
	if sk, err := svc.Get(ctx, "demo"); err != nil || len(sk.Functions) != 1 {
		t.Fatalf("a sync that was stopped stored the skill without reading it: %+v %v", sk, err)
	}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	for slug, n := range map[string]int{"demo": 2, "fresh": 1} {
		if sk, err := svc.Get(ctx, slug); err != nil || len(sk.Functions) != n {
			t.Fatalf("%s is not read later: %+v %v", slug, sk, err)
		}
	}
}

func TestSyncStoresASkillThatIsBroken(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, _, _ := outageOn(t)
	if _, err := repo.Save("demo", scripthost.Files{"index.ts": "export const = 1"}, "broken", "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if sk, err := svc.Get(ctx, "demo"); err != nil || len(sk.Functions) != 0 {
		t.Fatalf("%+v %v", sk, err)
	}
}

func TestUnchangedSkillsNeedNoScripts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _, o := outageOn(t)
	if err := svc.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	o.down.Store(true)
	o.calls.Store(0)
	if err := svc.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if n := o.calls.Load(); n != 0 {
		t.Fatalf("%d calls of the engine", n)
	}
}

func TestSyncKeepsTheDeviceResourcesOfASkill(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, _, o := outageOn(t)
	src := `import { fn, devices } from "popcan"
export const meta = { name: "Paste" }
export const paste = fn({ why: "Paste", needs: ["devices.control"], mutates: true }, () => devices.paste(0, "x"))
`
	if _, err := repo.Save("demo", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	o.down.Store(true)
	o.allow.Store(1)
	if err := svc.Sync(ctx); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Errorf("sync: %v", err)
	}
	if sk, err := svc.Get(ctx, "demo"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("stored without the resources its code uses: %+v %v", sk.Meta, err)
	}
}

func TestAHalfFinishedSeedCompletes(t *testing.T) {
	t.Parallel()
	names := func(svc *skills.Service) string {
		list, err := svc.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, sk := range list {
			out = append(out, sk.Slug)
		}
		return strings.Join(out, ",")
	}
	t.Run("scripts go away in the middle", func(t *testing.T) {
		svc, _, _, o := outageOn(t)
		o.down.Store(true)
		for allowed := range int32(3) {
			o.allow.Store(allowed)
			if err := svc.Seed(t.Context()); !errors.Is(err, scripthost.ErrUnavailable) {
				t.Fatal(err)
			}
		}
		o.down.Store(false)
		if err := svc.Prepare(t.Context()); err != nil || names(svc) != "com-greenleaf-example,weather" {
			t.Fatal(names(svc), err)
		}
	})
	t.Run("the server stopped in the middle", func(t *testing.T) {
		svc, _, _, _ := outageOn(t)
		seeds, err := skills.SeedFiles()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Save(t.Context(), "com-greenleaf-example", seeds["com-greenleaf-example"], "Add", "Popcan"); err != nil {
			t.Fatal(err)
		}
		if err := svc.Prepare(t.Context()); err != nil || names(svc) != "com-greenleaf-example,weather" {
			t.Fatal(names(svc), err)
		}
	})
	t.Run("a deleted example stays deleted", func(t *testing.T) {
		svc, _, _, _ := outageOn(t)
		if err := svc.Seed(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(t.Context(), "weather", "Owner"); err != nil {
			t.Fatal(err)
		}
		if err := svc.Prepare(t.Context()); err != nil || names(svc) != "com-greenleaf-example" {
			t.Fatal(names(svc), err)
		}
	})
	t.Run("skills of the owner are left alone", func(t *testing.T) {
		svc, _, _, _ := outageOn(t)
		if _, err := svc.Save(t.Context(), "demo", scripthost.Files{"index.ts": pingSrc}, "x", "Owner"); err != nil {
			t.Fatal(err)
		}
		if err := svc.Prepare(t.Context()); err != nil || names(svc) != "demo" {
			t.Fatal(names(svc), err)
		}
	})
}

func TestNothingIsRecordedWhileScriptsAreAway(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, _, o := outageOn(t)
	files := scripthost.Files{"index.ts": pingSrc, "index.test.ts": `import { test, expect } from "popcan/test"
import { ping } from "./index"
test("pings", () => { expect(ping({})).toBe(1) })`}
	if _, err := svc.Save(ctx, "demo", files, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	if run, err := svc.Test(ctx, "demo"); err != nil || len(run.Results) != 1 || !run.Results[0].OK {
		t.Fatalf("%+v %v", run, err)
	}
	o.down.Store(true)
	if _, err := svc.Test(ctx, "demo"); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Errorf("test: %v", err)
	}
	if sk, _ := svc.Get(ctx, "demo"); sk.Tests == nil || sk.Tests.Error != "" || len(sk.Tests.Results) != 1 {
		t.Errorf("the outage was stored as a failed test: %+v", sk.Tests)
	}
	failed := false
	_, err := svc.Call(ctx, owner, "demo#ping", nil, skills.Hooks{RunID: "run_1", Failed: func(skills.Failure) { failed = true }})
	if !errors.Is(err, scripthost.ErrUnavailable) || failed {
		t.Errorf("a run blames the skill: %v, failure %v", err, failed)
	}
	var em *huma.ErrorModel
	if he := skills.ErrToHTTP(err); !errors.As(he, &em) || em.Status != http.StatusServiceUnavailable || !strings.Contains(em.Detail, "scripts cannot run now") {
		t.Errorf("%v", he)
	}
	if _, _, err := svc.SaveDraft(ctx, agent, "Agent", "com-nobody-example", []skills.FileChange{{Path: "index.ts", Content: new(string(pingSrc))}}, false, "x"); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Errorf("a draft of a new skill skipped its checks: %v", err)
	}
	if d, _ := repo.Drafts("com-nobody-example"); len(d) != 0 {
		t.Error("the draft was written")
	}
}

func TestRenamesWaitForScripts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, repo, st, o := outageOn(t)
	if _, err := repo.Save("iki", scripthost.Files{"index.ts": ikiSrc}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	_, tree, _ := repo.Files("iki", "")
	for _, q := range []string{
		`INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', 'planned')`,
		`INSERT INTO skill_approvals (slug, name, tree_hash, needs, hosts, approved_at) VALUES ('lt-iki-app', 'refresh', '` + tree + `', '["apps:lt.iki.app"]', '[]', 1)`,
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	o.down.Store(true)
	for allowed := range int32(5) {
		o.allow.Store(allowed)
		if err := svc.Prepare(ctx); !errors.Is(err, scripthost.ErrUnavailable) {
			t.Fatalf("after %d calls: %v", allowed, err)
		}
		if _, _, err := repo.Files("iki", ""); err != nil && allowed < 4 {
			t.Fatalf("after %d calls the folder moved without meta.app: %v", allowed, err)
		}
		if _, err := svc.Save(ctx, "iki", scripthost.Files{"index.ts": pingSrc}, "x", "Owner"); !errors.Is(err, skills.ErrRenaming) {
			t.Fatalf("writes are open while a rename waits: %v", err)
		}
	}
	o.down.Store(false)
	if err := svc.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if files, _, err := repo.Files("lt-iki-app", ""); err != nil || !strings.Contains(files["index.ts"], `app: "lt.iki.app"`) {
		t.Fatal(err)
	}
	if sk, err := svc.Get(ctx, "lt-iki-app"); err != nil || len(sk.Functions) != 2 || sk.Functions[1].Status != skills.StatusApproved {
		t.Fatalf("the approval did not survive the wait: %+v %v", sk.Functions, err)
	}
}
