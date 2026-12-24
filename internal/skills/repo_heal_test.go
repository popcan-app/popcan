package skills_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

var ikiFiles = scripthost.Files{
	"index.ts":            ikiSrc,
	"main.ts":             "export const x = 1\n",
	"index.test.ts":       "export {}\n",
	"fixtures/tapes.json": "[]\n",
}

func openRepo(t *testing.T, dir string) *skills.Repo {
	t.Helper()
	repo, err := skills.OpenRepo(dir, clock)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Heal(); err != nil {
		t.Fatal(err)
	}
	return repo
}

func assertClean(t *testing.T, dir string) {
	t.Helper()
	r, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	st, err := w.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !st.IsClean() {
		t.Fatalf("the worktree differs from HEAD:\n%s", st)
	}
}

func assertGone(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s is still there: %v", p, err)
		}
	}
}

// renamedOnDisk follows the owner's path: a skill saved under its old name, renamed after its app
// by FinishRenames at start, then the server restarted.
func renamedOnDisk(t *testing.T) (string, *skills.Service) {
	t.Helper()
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "skills")
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	repo := openRepo(t, dir)
	if _, err := repo.Save("iki", ikiFiles, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO skill_renames (old, new, package, state) VALUES ('iki', 'lt-iki-app', 'lt.iki.app', 'planned')`); err != nil {
		t.Fatal(err)
	}
	svc := skills.New(repo, st.Q, runnertest.New(t), skills.Deps{}, clock)
	if err := svc.FinishRenames(ctx); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(dir, "iki"), filepath.Join(dir, "workflows"))
	assertClean(t, dir)

	svc = skills.New(openRepo(t, dir), st.Q, runnertest.New(t), skills.Deps{}, clock)
	if err := svc.FinishRenames(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	return dir, svc
}

func TestDeleteAfterRename(t *testing.T) {
	t.Parallel()
	dir, svc := renamedOnDisk(t)
	if err := svc.Delete(t.Context(), "lt-iki-app", "Owner"); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(dir, "apps", "lt.iki.app"))
	assertClean(t, dir)
}

func TestDeleteWithIndexWrittenByAnotherUser(t *testing.T) {
	t.Parallel()
	dir, svc := renamedOnDisk(t)
	index := filepath.Join(dir, ".git", "index")
	if err := os.Chmod(index, 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(index, os.O_WRONLY, 0); err == nil {
		_ = f.Close()
		t.Skip("running as root: a read-only index is still writable")
	}
	if err := svc.Delete(t.Context(), "lt-iki-app", "Owner"); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(dir, "apps", "lt.iki.app"))
	assertClean(t, dir)
}

func TestDeleteFailureRestoresHead(t *testing.T) {
	t.Parallel()
	dir, svc := renamedOnDisk(t)
	stuck := filepath.Join(dir, "apps", "lt.iki.app", "zz")
	if err := os.MkdirAll(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stuck, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	if err := os.Remove(filepath.Join(stuck, "f")); err == nil {
		t.Skip("running as root: a read-only folder can still be emptied")
	}
	if err := svc.Delete(t.Context(), "lt-iki-app", "Owner"); !errors.Is(err, skills.ErrStorage) {
		t.Fatalf("got %v", err)
	}
	for name := range ikiFiles {
		if _, err := os.Stat(filepath.Join(dir, "apps", "lt.iki.app", name)); err != nil {
			t.Fatalf("a failed delete left %s missing: %v", name, err)
		}
	}
	if files, _, err := svc.Repo().Files("lt-iki-app", ""); err != nil || len(files) != len(ikiFiles) {
		t.Fatalf("%v %v", files, err)
	}
	_ = os.Chmod(stuck, 0o700)
	if err := svc.Delete(t.Context(), "lt-iki-app", "Owner"); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(dir, "apps", "lt.iki.app"))
	assertClean(t, dir)
}

func TestHealRestoresDrift(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "skills")
	repo := openRepo(t, dir)
	if _, err := repo.Save("lt-iki-app", ikiFiles, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "apps", "lt.iki.app", "index.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apps", "lt.iki.app", "main.ts"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"iki/fixtures", "greenleaf/lib", "greenleaf/fixtures", "iki-wallet"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "stray.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	if err := os.Chmod(index, 0o444); err != nil {
		t.Fatal(err)
	}

	openRepo(t, dir)
	assertClean(t, dir)
	assertGone(t, filepath.Join(dir, "iki"), filepath.Join(dir, "greenleaf"), filepath.Join(dir, "iki-wallet"), filepath.Join(dir, "stray.txt"))
	for name, want := range ikiFiles {
		got, err := os.ReadFile(filepath.Join(dir, "apps", "lt.iki.app", name))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	f, err := os.OpenFile(index, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("the index is still not writable: %v", err)
	}
	_ = f.Close()
}

func TestSaveDropsEmptyFolders(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "skills")
	repo := openRepo(t, dir)
	if _, err := repo.Save("lt-iki-app", ikiFiles, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Save("lt-iki-app", scripthost.Files{"index.ts": ikiSrc}, "second", "Owner"); err != nil {
		t.Fatal(err)
	}
	assertGone(t, filepath.Join(dir, "apps", "lt.iki.app", "fixtures"))
	assertClean(t, dir)
}
