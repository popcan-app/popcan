package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/skills"
)

func TestTheHistoryOfAServerApp(t *testing.T) {
	t.Parallel()
	e, _ := withServer(t)
	s, ctx := e.svc, t.Context()
	keep := func(app, compose string, own map[string]skills.ServerOwnPut) string {
		t.Helper()
		tree, err := s.PutServerFiles(ctx, app, map[string]string{"compose.yaml": compose}, own, "Owner")
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	first := keep("notes", notesText, map[string]skills.ServerOwnPut{"a.conf": {Data: "one\n"}, "logo": {Data: "\x00\x01"}})
	keep("other", strings.ReplaceAll(notesText, "notes", "other"), nil)
	put(t, e, map[string]string{"server/notes/NOTES.md": "Mind the port\n"})
	keep("notes", notesText, map[string]skills.ServerOwnPut{"a.conf": {Data: "two\n", Run: true}, "logo": {Data: "\x00\x01\x02"}, "long": {Data: strings.Repeat("x\n", 20000)}})
	third := keep("notes", notesText+"# three\n", nil)

	all, more, err := s.ServerHistory("notes", "", 10)
	if err != nil || more != "" || len(all) != 3 || all[0].Tree != third || all[2].Tree != first {
		t.Fatalf("%+v %q %v", all, more, err)
	}
	if !slices.Equal(all[1].Files, []string{"files/a.conf", "files/logo", "files/long"}) || !slices.Equal(all[0].Files, []string{"compose.yaml"}) || all[0].Author != "Owner" {
		t.Fatalf("%+v", all)
	}
	page, more, err := s.ServerHistory("notes", "", 2)
	if err != nil || len(page) != 2 || more != page[1].Hash {
		t.Fatal(page, more, err)
	}
	if page, more, err = s.ServerHistory("notes", more, 2); err != nil || len(page) != 1 || more != "" || page[0].Tree != first {
		t.Fatal(page, more, err)
	}
	if got, err := s.ServerFiles("notes", all[2].Hash); err != nil || got["compose.yaml"] != notesText || len(got) != 1 {
		t.Fatal(got, err)
	}
	if own, err := s.ServerOwn("notes", all[2].Hash); err != nil || ownNames(own) != "a.conf logo" {
		t.Fatal(own, err)
	}

	diff, err := s.ServerDifferences("notes", "", all[1].Hash)
	if err != nil || len(diff) != 3 {
		t.Fatal(diff, err)
	}
	text, logo, long := diff[0], diff[1], diff[2]
	if !strings.Contains(text.Patch, "-one\n+two\n") || !text.Text || text.OldRun || !text.NewRun || text.Status != "modified" {
		t.Errorf("%+v", text)
	}
	if logo.Text || logo.Patch != "" || logo.Old != 2 || logo.New != 3 {
		t.Errorf("%+v", logo)
	}
	if !long.Cut || long.Patch != "" || long.Status != "added" {
		t.Errorf("%+v", long)
	}
	if diff, err = s.ServerDifferences("notes", all[0].Hash, all[2].Hash); err != nil || len(diff) != 4 || diff[3].Status != "deleted" {
		t.Errorf("%+v %v", diff, err)
	}
	if diff, err = s.ServerDifferences("notes", "", all[2].Hash); err != nil || len(diff) != 3 || diff[0].Status != "added" {
		t.Errorf("%+v %v", diff, err)
	}
	if diff, err = s.ServerDifferences("notes", "nothing", ""); err != nil || len(diff) != 4 || diff[1].Status != "added" || !strings.Contains(diff[1].Patch, "+two\n") {
		t.Errorf("%+v %v", diff, err)
	}

	for _, bad := range []string{"main", "HEAD", strings.Repeat("0", 40), "../" + all[0].Hash} {
		if _, err := s.ServerFiles("notes", bad); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s: %v", bad, err)
		}
		if _, _, err := s.ServerHistory("notes", bad, 2); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("before %s: %v", bad, err)
		}
	}
	if got, err := s.ServerFiles("other", all[2].Hash); !errors.Is(err, skills.ErrNotFound) {
		t.Error("a commit from before the app has it", got, err)
	}
}
