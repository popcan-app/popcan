package skills_test

import (
	"context"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

const ikiSrc = `import { fn } from "popcan"
export const meta = { name: "IKI", needs: ["apps:lt.iki.app"] }
export const refresh = fn({ why: "Refresh", needs: ["apps:lt.iki.app"] }, () => 1)
`

func TestFinishRenames(t *testing.T) {
	for _, from := range []string{"planned", "moved"} {
		t.Run(from, func(t *testing.T) {
			ctx := t.Context()
			st, err := store.Open(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			var notes []string
			svc := skills.New(skills.MemoryRepo(clock), st.Q, scripthost.New(nil, nil), skills.Deps{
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
			for _, q := range []string{
				`INSERT INTO skills (slug, tree_hash, commit_hash, meta, updated_at) VALUES ('lt-iki-app', '` + tree + `', 'c', '{}', 1)`,
				`INSERT INTO skill_approvals (slug, name, tree_hash, needs, hosts, approved_at) VALUES ('lt-iki-app', 'refresh', '` + tree + `', '[]', '[]', 1)`,
				`INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', '` + from + `'), ('iki-old', NULL, 'lt.iki.app', 'duplicate')`,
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
			if from == "planned" && !strings.Contains(files["index.ts"], `app: "lt.iki.app"`) {
				t.Fatalf("meta.app was not added: %s", files["index.ts"])
			}
			if d, _ := repo.Drafts("lt-iki-app"); len(d) != 1 {
				t.Fatalf("the draft did not move: %v", d)
			}
			if len(moved) != 1 || moved[0] != "iki>lt-iki-app" || len(notes) != 1 || !strings.Contains(notes[0], "iki-old") {
				t.Fatalf("%v %v", moved, notes)
			}
			var approved string
			_ = st.DB.QueryRowContext(ctx, `SELECT tree_hash FROM skill_approvals WHERE slug = 'lt-iki-app'`).Scan(&approved)
			if from == "planned" && approved != newTree {
				t.Fatal("the approval did not follow the new tree")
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
			if err := svc.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			if sk, err := svc.Get(ctx, "lt-iki-app"); err != nil || len(sk.Functions) != 1 || sk.App != "lt.iki.app" {
				t.Fatalf("%+v %v", sk, err)
			}
		})
	}
}
