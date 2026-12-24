package skills_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const ikiSrc = `import { fn } from "popcan"
export const meta = { name: "IKI", needs: ["apps:lt.iki.app"] }
export const refresh = fn({ why: "Refresh", needs: ["apps:lt.iki.app"] }, () => 1)
export const ping = fn({ why: "Ping" }, () => 2)
`

func TestFinishRenames(t *testing.T) {
	t.Parallel()
	for _, from := range []string{"planned", "crashed", "moved"} {
		t.Run(from, func(t *testing.T) {
			ctx := t.Context()
			st, err := store.Open(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			var notes []string
			svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{
				Notify: func(_ context.Context, _, title, _ string) error { notes = append(notes, title); return nil },
			}, clock)
			var moved []string
			svc.SetRenamer(func(old, new string) error { moved = append(moved, old+">"+new); return nil })
			repo := svc.Repo()
			folder := "iki"
			if from == "moved" {
				folder = "lt-iki-app"
			}
			if _, err := repo.Save(folder, scripthost.Files{"index.ts": ikiSrc}, "first", "Owner"); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.SaveDraft("agent-builtin", "iki", "", scripthost.Files{"index.ts": ikiSrc + "// draft\n"}, "draft", "Agent"); err != nil {
				t.Fatal(err)
			}
			_, tree, _ := repo.Files(folder, "")
			state := from
			if from == "crashed" {
				state = "planned"
				edited := strings.Replace(ikiSrc, "meta = { ", `meta = { app: "lt.iki.app", `, 1)
				if _, err := repo.Move("iki", "lt-iki-app", scripthost.Files{"index.ts": edited}, "Rename", "Popcan"); err != nil {
					t.Fatal(err)
				}
			}
			for _, q := range []string{
				`INSERT INTO skills (slug, tree_hash, commit_hash, meta, updated_at) VALUES ('lt-iki-app', '` + tree + `', 'c', '{}', 1)`,
				`INSERT INTO skill_approvals (slug, name, tree_hash, needs, hosts, approved_at) VALUES ('lt-iki-app', 'refresh', '` + tree + `', '[]', '[]', 1), ('lt-iki-app', 'ping', '` + tree + `', '[]', '[]', 1)`,
				`INSERT INTO skill_applies (id, slug, actor, caller, kind, status, from_tree, to_tree, created_at) VALUES ('ap_1', 'lt-iki-app', 'agent-builtin', 'Agent', 'self', 'applied', 'x', '` + tree + `', 1)`,
				`INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', '` + state + `'), ('iki-old', NULL, 'lt.iki.app', 'duplicate')`,
			} {
				if _, err := st.DB.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := svc.FinishRenames(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := repo.Files("iki", ""); err == nil {
				t.Fatal("the old folder stayed")
			}
			files, newTree, err := repo.Files("lt-iki-app", "")
			if err != nil {
				t.Fatal(err)
			}
			if from != "moved" && !strings.Contains(files["index.ts"], `app: "lt.iki.app"`) {
				t.Fatalf("meta.app was not added: %s", files["index.ts"])
			}
			if d, _ := repo.Drafts("lt-iki-app"); len(d) != 1 {
				t.Fatalf("the draft did not move: %v", d)
			}
			if len(moved) != 1 || moved[0] != "iki>lt-iki-app" || len(notes) != 1 || !strings.Contains(notes[0], "iki-old") {
				t.Fatalf("%v %v", moved, notes)
			}
			var approved, ping, applied string
			_ = st.DB.QueryRowContext(ctx, `SELECT tree_hash FROM skill_approvals WHERE slug = 'lt-iki-app' AND name = 'refresh'`).Scan(&approved)
			_ = st.DB.QueryRowContext(ctx, `SELECT tree_hash FROM skill_approvals WHERE slug = 'lt-iki-app' AND name = 'ping'`).Scan(&ping)
			_ = st.DB.QueryRowContext(ctx, `SELECT to_tree FROM skill_applies WHERE id = 'ap_1'`).Scan(&applied)
			if approved != newTree || applied != newTree {
				t.Fatal("the approval or the self-applied change did not follow the new tree")
			}
			if from != "moved" && ping != tree {
				t.Fatal("an approval followed a function that meta.app lets reach the app for the first time")
			}
			rows, _ := st.Q.ListSkillRenames(ctx)
			for _, r := range rows {
				if r.State != "done" {
					t.Fatalf("%+v", r)
				}
			}
			if from == "moved" {
				return
			}
			hist, err := svc.History(ctx, "lt-iki-app", 0)
			if err != nil || len(hist) != 2 || hist[1].Message != "first" {
				t.Fatalf("the history before the rename is lost: %+v %v", hist, err)
			}
			if old, _, err := svc.FilesAt(ctx, "lt-iki-app", hist[1].Hash); err != nil || old["index.ts"] != ikiSrc {
				t.Fatalf("the version before the rename cannot be read: %v", err)
			}
			if d, err := svc.Diff(ctx, "lt-iki-app", hist[0].Hash); err != nil || len(d) != 1 || d[0].Path != "index.ts" || d[0].Status != "modified" {
				t.Fatalf("the rename commit's diff: %+v %v", d, err)
			}
			if err := svc.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			sk, err := svc.Get(ctx, "lt-iki-app")
			if err != nil || len(sk.Functions) != 2 || sk.App != "lt.iki.app" {
				t.Fatalf("%+v %v", sk, err)
			}
			for _, f := range sk.Functions {
				if want := map[string]string{"refresh": skills.StatusApproved, "ping": skills.StatusPending}[f.Name]; f.Status != want {
					t.Fatalf("%s is %s, not %s", f.Name, f.Status, want)
				}
			}
		})
	}
}

func TestRenamingGatesWrites(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	if _, err := svc.Repo().Save("iki", scripthost.Files{"index.ts": ikiSrc}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', 'planned')`); err != nil {
		t.Fatal(err)
	}
	if err := svc.HoldRenames(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "lt-iki-app", scripthost.Files{"index.ts": ikiSrc}, "x", "Owner"); !errors.Is(err, skills.ErrRenaming) {
		t.Fatalf("a save went through before the renames began: %v", err)
	}
	svc.SetRenamer(func(_, _ string) error { return errors.New("disk") })
	if err := svc.FinishRenames(ctx); !errors.Is(err, skills.ErrRenaming) {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "lt-iki-app", scripthost.Files{"index.ts": ikiSrc}, "x", "Owner"); !errors.Is(err, skills.ErrRenaming) {
		t.Fatalf("a save went through while the folder was half renamed: %v", err)
	}
	if _, _, err := svc.SaveDraft(ctx, owner, "Owner", "lt-iki-app", nil, true, "x"); !errors.Is(err, skills.ErrRenaming) {
		t.Fatal(err)
	}
	if _, err := svc.Call(ctx, owner, "lt-iki-app#refresh", nil, skills.Hooks{}); !errors.Is(err, skills.ErrRenaming) {
		t.Fatal(err)
	}
	svc.SetRenamer(nil)
	if err := svc.FinishRenames(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Call(ctx, owner, "lt-iki-app#refresh", nil, skills.Hooks{}); errors.Is(err, skills.ErrRenaming) {
		t.Fatal(err)
	}
}

func TestRevertAcrossRename(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	repo := svc.Repo()
	if _, err := repo.Save("iki", scripthost.Files{"index.ts": ikiSrc}, "approved", "Owner"); err != nil {
		t.Fatal(err)
	}
	_, from, _ := repo.Files("iki", "")
	if _, err := repo.Save("iki", scripthost.Files{"index.ts": strings.Replace(ikiSrc, "() => 1", "() => 3", 1)}, "agent", "Agent"); err != nil {
		t.Fatal(err)
	}
	_, to, _ := repo.Files("iki", "")
	prev := `[{"Slug":"iki","Name":"refresh","TreeHash":"` + from + `","Needs":"[\"apps:lt.iki.app\"]","Hosts":"[]","ApprovedAt":1},{"Slug":"iki","Name":"ping","TreeHash":"` + from + `","Needs":"[]","Hosts":"[]","ApprovedAt":1}]`
	for _, q := range []string{
		`INSERT INTO skills (slug, tree_hash, commit_hash, meta, updated_at) VALUES ('lt-iki-app', '` + to + `', 'c', '{}', 1)`,
		`INSERT INTO skill_apps (slug, package) VALUES ('lt-iki-app', 'lt.iki.app')`,
		`INSERT INTO skill_applies (id, slug, actor, caller, kind, status, from_tree, to_tree, approvals, created_at) VALUES ('ap_1', 'lt-iki-app', 'agent-builtin', 'Agent', 'self', 'applied', '` + from + `', '` + to + `', '` + prev + `', 1)`,
		`INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', 'planned')`,
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.FinishRenames(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	sk, err := svc.Revert(ctx, "ap_1")
	if err != nil {
		t.Fatalf("the change applied before the rename cannot be reverted: %v", err)
	}
	files, _, _ := repo.Files("lt-iki-app", "")
	if !strings.Contains(files["index.ts"], "() => 1") || !strings.Contains(files["index.ts"], `app: "lt.iki.app"`) || sk.App != "lt.iki.app" {
		t.Fatalf("%+v %s", sk, files["index.ts"])
	}
	for _, f := range sk.Functions {
		if want := map[string]string{"refresh": skills.StatusApproved, "ping": skills.StatusPending}[f.Name]; f.Status != want {
			t.Fatalf("%s is %s, not %s", f.Name, f.Status, want)
		}
	}
}
