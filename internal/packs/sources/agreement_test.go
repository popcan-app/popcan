package sources

import (
	"strings"
	"testing"
)

func TestASourceSaysWhatItAsksOfContributors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "team/packs")
	text := agreementTitle + "\nVersion 3\n\nWords.\n"
	r.commit(join(pack("one", 1), map[string]string{"CLA.md": text, "cla/ada.md": "yes"}))
	h := overSSH(t, root)
	b := newBench(t, nil)
	s := b.addKey(t, h, "team/packs")
	h.let(s.PublicKey)
	b.look(t, s.ID)
	got, file, err := b.Agreement(t.Context(), s.ID, "Ann-B")
	want := "I have read and agree to the Popcan Contributor License Agreement, version 3 (CLA.md).\n\nGitHub account: ann-b\n"
	if err != nil || got != text || len(file) != 1 || string(file["cla/ann-b.md"]) != want {
		t.Fatalf("%q %q %v", got, file, err)
	}
	asks := func(login string) string {
		t.Helper()
		got, _, err := b.Agreement(t.Context(), s.ID, login)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if asks("ADA") != "" {
		t.Error("it asks somebody who accepted")
	}
	r.commit(map[string]string{"CLA.md": strings.Replace(text, "Popcan", "Other", 1)})
	b.look(t, s.ID)
	if asks("ann") != "" {
		t.Error("the file speaks of another agreement")
	}
	if got, _, err := b.Agreement(t.Context(), Community, "ann"); err != nil || got != "" {
		t.Error(got, err)
	}
}
