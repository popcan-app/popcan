package skills_test

import (
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func countObjects(t *testing.T, dir string) int {
	t.Helper()
	r, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	it, err := r.Storer.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	_ = it.ForEach(func(plumbing.EncodedObject) error {
		n++
		return nil
	})
	return n
}

func TestDraftFilesWritesNothingToTheRepository(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	repo := openRepo(t, dir)
	edit := func(src string) func(string, string, bool) (string, bool, error) {
		return func(string, string, bool) (string, bool, error) { return src, true, nil }
	}
	if err := repo.EditDraft("agent", []string{"shared/deep/base.ts"}, false, "edit", "Agent", edit("export const base = 3\n")); err != nil {
		t.Fatal(err)
	}
	before := countObjects(t, dir)
	diff, err := repo.DraftFiles("agent", []string{"shared/deep/base.ts", "shared/none.ts"})
	if err != nil || len(diff) != 1 || diff[0].Status != "added" || !strings.Contains(diff[0].Patch, "+export const base = 3") {
		t.Fatalf("%+v %v", diff, err)
	}
	if after := countObjects(t, dir); after != before {
		t.Fatalf("a diff wrote %d objects", after-before)
	}
}
