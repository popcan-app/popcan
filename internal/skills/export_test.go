package skills

import (
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func CommitUnchecked(t *testing.T, r *Repo, slug string, files scripthost.Files) string {
	t.Helper()
	w, err := r.r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range files {
		f, err := r.fs.Create(slug + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		_, werr := f.Write([]byte(src))
		if cerr := f.Close(); werr != nil || cerr != nil {
			t.Fatal(werr, cerr)
		}
		if _, err := w.Add(slug + "/" + name); err != nil {
			t.Fatal(err)
		}
	}
	h, err := r.commitAll(w, "test", "x", "Token tok_1")
	if err != nil {
		t.Fatal(err)
	}
	return h
}
