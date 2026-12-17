package skills

import (
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

func legacyRoot(t *testing.T, r *Repo, all map[string]scripthost.Files) plumbing.Hash {
	t.Helper()
	root := workspace.Tree{}
	for slug, files := range all {
		for p, src := range files {
			b, err := r.putBlob(src)
			if err != nil {
				t.Fatal(err)
			}
			root[strings.TrimPrefix(slug+"/"+p, "/")] = b
		}
	}
	h, err := r.writeTree(root)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// CommitLegacy commits skills as they lay before the workspace: a folder per slug at the root.
func CommitLegacy(t *testing.T, r *Repo, msg string, all map[string]scripthost.Files) string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	h, err := r.commitTree("test", legacyRoot(t, r, all), msg, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// DraftLegacy writes a draft on the branch it had before the workspace.
func DraftLegacy(t *testing.T, r *Repo, actor, slug, base string, files scripthost.Files) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	sig := object.Signature{Name: "Agent", Email: "x@popcan.invalid", When: r.now()}
	h, err := r.writeObject(&object.Commit{Author: sig, Committer: sig, Message: "old draft" + oldDraftBase + base, TreeHash: legacyRoot(t, r, map[string]scripthost.Files{slug: files})}, plumbing.CommitObject)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.r.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(oldDraftPrefix+actor+"/"+slug), h)); err != nil {
		t.Fatal(err)
	}
}

// LegacyVersion is the version of the skill on such a branch.
func LegacyVersion(t *testing.T, r *Repo, actor, slug string) string {
	t.Helper()
	ref, err := r.r.Storer.Reference(plumbing.ReferenceName(oldDraftPrefix + actor + "/" + slug))
	if err != nil {
		t.Fatal(err)
	}
	_, v, err := r.Files(slug, ref.Hash().String())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Branches lists the repository's branches.
func Branches(t *testing.T, r *Repo) []string {
	t.Helper()
	it, err := r.r.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	_ = it.ForEach(func(ref *plumbing.Reference) error {
		out = append(out, ref.Name().String())
		return nil
	})
	return out
}

func FuzzDraftNotes(f *testing.F) {
	f.Add("Draft" + draftNotes + `{"shop":{"message":"m","author":"a","at":1},"../x":{}}`)
	f.Add("Draft")
	f.Add(draftNotes + "{")
	f.Fuzz(func(t *testing.T, msg string) {
		for slug, n := range parseDraftNotes(msg) {
			if slug != "" && !ValidSlug(slug) || len(n.Message) > 200 || len(n.Author) > 200 {
				t.Fatalf("%q %+v", slug, n)
			}
		}
	})
}
