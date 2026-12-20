package skills

import (
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

func CommitUnchecked(t *testing.T, r *Repo, slug string, files scripthost.Files) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	h, err := r.change("test", "x", "Token tok_1", func(t workspace.Tree) error { return r.put(t, slug, files) })
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// PutUnchecked commits a file of the workspace past the service.
func PutUnchecked(t *testing.T, r *Repo, p, src string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.change("test", "x", "Token tok_1", func(t workspace.Tree) (err error) {
		t[p], err = r.putBlob(src)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func RootTree(t *testing.T, r *Repo) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		t.Fatal(err)
	}
	return c.TreeHash.String()
}

func HeadHash(t *testing.T, r *Repo) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := r.head()
	if err != nil || c == nil {
		t.Fatal(err)
	}
	return c.Hash.String()
}

// LayoutOnly is Layout stopped before the drafts.
func LayoutOnly(t *testing.T, r *Repo, apps map[string]string) {
	t.Helper()
	for slug, pkg := range apps {
		r.SetApp(slug, pkg)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.main(); err != nil {
		t.Fatal(err)
	}
}

// BreakDraft makes an actor's draft name a commit the repository does not have, as a power cut can.
func BreakDraft(t *testing.T, r *Repo, actor string) {
	t.Helper()
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(draftRefName(actor), plumbing.NewHash("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"))); err != nil {
		t.Fatal(err)
	}
}

// BreakClone makes the branch of the owner's git clients name a commit the repository does not have.
func BreakClone(t *testing.T, r *Repo) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(cloneRef, plumbing.NewHash("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"))); err != nil {
		t.Fatal(err)
	}
}

var CheckViews = checkViews

func SetFixtureTime(t *testing.T, d time.Duration) {
	was := fixtureSQLTime
	fixtureSQLTime = d
	t.Cleanup(func() { fixtureSQLTime = was })
}

func SetMaxDrawn(t *testing.T, n int) {
	was := maxDrawnBytes
	maxDrawnBytes = n
	t.Cleanup(func() { maxDrawnBytes = was })
}
