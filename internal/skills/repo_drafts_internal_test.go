package skills

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
)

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
