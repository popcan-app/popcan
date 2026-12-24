package skills_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const webSrc = `import { fn } from "popcan"
export const meta = { name: "Site", needs: ["web"] }
export const read = fn({ why: "Read", needs: ["web"] }, () => 1)
`

// vintedSrc names its app only through a constant, as code may.
const vintedSrc = `import { fn } from "popcan"
const app = "com.vinted"
export const meta = { name: "Vinted", app }
export const watch = fn({ why: "Watch" }, () => 5)
`

func oldSkills() map[string]scripthost.Files {
	return map[string]scripthost.Files{
		"lt-iki-app": {"index.ts": strings.Replace(ikiSrc, `name: "IKI"`, `name: "IKI", app: "lt.iki.app"`, 1), "fixtures/a.json": "{}", "AGENTS.md": "old notes"},
		"com-vinted": {"index.ts": vintedSrc},
		"site":       {"index.ts": webSrc},
		// Names of the workspace's own folders were good names for skills.
		"apps":   {"index.ts": aloneSrc},
		"shared": {"index.ts": aloneSrc, "money.ts": "export const x = 1\n"},
		"tasks":  {"index.ts": aloneSrc},
	}
}

type oldServer struct {
	dir string
	st  *store.Store
	svc *skills.Service
}

var oldApps = map[string]string{"lt-iki-app": "lt.iki.app", "com-vinted": "com.vinted"}

// start opens the repository the way the server does.
func (o *oldServer) start(t *testing.T) {
	t.Helper()
	repo := openRepo(t, o.dir)
	if err := repo.Layout(oldApps); err != nil {
		t.Fatal(err)
	}
	o.svc = skills.New(repo, o.st.Q, runnertest.New(t), skills.Deps{}, clock)
	if err := o.svc.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// before is a server from before the workspace: a folder per skill at the root of the repository,
// two versions of one of them, approvals, and a draft on a branch of its own.
func before(t *testing.T) (*oldServer, map[string]string) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	o := &oldServer{dir: filepath.Join(t.TempDir(), "skills"), st: st}
	repo := openRepo(t, o.dir)
	first := oldSkills()
	first["site"]["index.ts"] = strings.Replace(webSrc, "=> 1", "=> 0", 1)
	skills.CommitLegacy(t, repo, "First", first)
	skills.CommitLegacy(t, repo, "Second", oldSkills())
	o.svc = skills.New(repo, st.Q, runnertest.New(t), skills.Deps{}, clock)
	if err := o.svc.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	for slug := range oldSkills() {
		versions[slug] = approveAll(t, o.svc, slug).TreeHash
	}
	skills.DraftLegacy(t, repo, "mcp-tok-1", "site", versions["site"], scripthost.Files{"index.ts": webSrc, "notes.md": "draft"})
	if _, err := os.Stat(filepath.Join(o.dir, "site", "index.ts")); err != nil {
		t.Fatal("the old layout is at the root", err)
	}
	return o, versions
}

func (o *oldServer) check(t *testing.T, versions map[string]string) {
	t.Helper()
	ctx := t.Context()
	for slug, dir := range map[string]string{"lt-iki-app": "apps/lt.iki.app", "com-vinted": "apps/com.vinted", "site": "browser/site", "apps": "workflows/apps", "shared": "workflows/shared", "tasks": "workflows/tasks"} {
		if _, err := os.Stat(filepath.Join(o.dir, dir, "index.ts")); err != nil {
			t.Errorf("%s: %v", slug, err)
		}
		sk, err := o.svc.Get(ctx, slug)
		if err != nil || sk.TreeHash != versions[slug] {
			t.Fatalf("%s: the version changed: %+v %v", slug, sk, err)
		}
		for _, f := range sk.Functions {
			if f.Status != skills.StatusApproved {
				t.Errorf("%s#%s lost its approval", slug, f.Name)
			}
		}
		files, _, err := o.svc.Repo().Files(slug, "")
		if err != nil || len(files) != len(oldSkills()[slug]) {
			t.Errorf("%s: %v %v", slug, files, err)
		}
	}
	for _, ref := range []string{"com-vinted#watch", "com.vinted#watch"} {
		if out, err := o.svc.Call(ctx, agent, ref, nil, skills.Hooks{}); err != nil || string(out) != "5" {
			t.Errorf("%s: %s %v", ref, out, err)
		}
	}
	hist, err := o.svc.History(ctx, "site", 0)
	if err != nil || len(hist) != 2 || hist[0].Message != "Second" || hist[1].Message != "First" {
		t.Fatal("the move is no change of the skill", hist, err)
	}
	if diff, err := o.svc.Diff(ctx, "site", hist[0].Hash); err != nil || len(diff) != 1 || diff[0].Path != "index.ts" || diff[0].Status != "modified" {
		t.Fatal(diff, err)
	}
	if old, _, err := o.svc.FilesAt(ctx, "site", hist[1].Hash); err != nil || !strings.Contains(old["index.ts"], "=> 0") {
		t.Fatal(old, err)
	}
	files, _, draft, err := o.svc.Working(agent, "site")
	if err != nil || !draft || files["notes.md"] != "draft" {
		t.Fatal("the draft is lost", files, err)
	}
	if b := skills.Branches(t, o.svc.Repo()); slices.ContainsFunc(b, func(n string) bool { return strings.HasPrefix(n, "refs/heads/drafts/") }) {
		t.Fatal("old draft branches stay", b)
	}
	if _, err := os.Stat(filepath.Join(o.dir, "site")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the old folder stays", err)
	}
	assertClean(t, o.dir)
}

func TestLayoutKeepsEverything(t *testing.T) {
	t.Parallel()
	o, versions := before(t)
	o.start(t)
	o.check(t, versions)
	head := skills.HeadHash(t, o.svc.Repo())
	o.start(t)
	if now := skills.HeadHash(t, o.svc.Repo()); now != head {
		t.Fatal("the second start moved main")
	}
	o.check(t, versions)
	if res, err := o.svc.ApplyDraft(t.Context(), agent, "MCP client", "site", ""); err != nil || !res.Applied {
		t.Fatal("a draft from before lands", res, err)
	}
}

// TestLayoutCutShort stops the migration at each point where the process can go and starts again.
func TestLayoutCutShort(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(t *testing.T, o *oldServer){
		"before anything": func(*testing.T, *oldServer) {},
		"main moved, the worktree did not": func(t *testing.T, o *oldServer) {
			skills.LayoutOnly(t, openRepo(t, o.dir), oldApps)
			for _, d := range []string{"apps", "browser", "workflows"} {
				if err := os.RemoveAll(filepath.Join(o.dir, d)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Join(o.dir, "site"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(o.dir, "site", "index.ts"), []byte(webSrc), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"the drafts did not": func(t *testing.T, o *oldServer) {
			skills.LayoutOnly(t, openRepo(t, o.dir), oldApps)
		},
		"a draft is in both places": func(t *testing.T, o *oldServer) {
			repo := openRepo(t, o.dir)
			if err := repo.Layout(oldApps); err != nil {
				t.Fatal(err)
			}
			_, v, err := repo.Files("site", "")
			if err != nil {
				t.Fatal(err)
			}
			skills.DraftLegacy(t, repo, "mcp-tok-1", "site", v, scripthost.Files{"index.ts": webSrc, "notes.md": "draft"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			o, versions := before(t)
			stop(t, o)
			o.start(t)
			o.check(t, versions)
		})
	}
}

// TestLayoutOfARestoredBackup brings an old repository back under a server that already moved on.
func TestLayoutOfARestoredBackup(t *testing.T) {
	t.Parallel()
	o, versions := before(t)
	saved := filepath.Join(t.TempDir(), "backup")
	if err := os.CopyFS(saved, os.DirFS(o.dir)); err != nil {
		t.Fatal(err)
	}
	o.start(t)
	if err := os.RemoveAll(o.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(o.dir, os.DirFS(saved)); err != nil {
		t.Fatal(err)
	}
	o.start(t)
	o.check(t, versions)
}

func TestLayoutOfAnEmptyRepository(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "skills")
	repo := openRepo(t, dir)
	if err := repo.Layout(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Save("shop", scripthost.Files{"index.ts": aloneSrc}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "workflows", "shop", "index.ts")); err != nil {
		t.Fatal(err)
	}
	assertClean(t, dir)
}
