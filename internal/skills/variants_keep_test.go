package skills_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func putSet(t *testing.T, r *skills.Repo, actor, slug string) []skills.StoredVariant {
	t.Helper()
	files := []scripthost.Files{{"index.tsx": "export default 1\n"}, {"index.tsx": "export default 2\n"}}
	drawn := []json.RawMessage{json.RawMessage(`{"n":1}`), json.RawMessage(`{"n":2}`)}
	work, err := r.WorkingTree(actor, slug)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.PutVariants(actor, slug, "", work, []string{"a", "b"}, files, drawn)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestVariantsOlderThanAWeekAreGone(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	r := skills.MemoryRepo(func() time.Time { return now })
	kept := putSet(t, r, "tok-1", "cups")
	now = now.Add(8 * 24 * time.Hour)
	if waiting, _, err := r.Variants("tok-1", "cups"); err != nil || len(waiting) != 0 {
		t.Fatalf("an old set still waits: %+v %v", waiting, err)
	}
	if actors, err := r.VariantActors("cups"); err != nil || len(actors) != 0 {
		t.Fatalf("%v %v", actors, err)
	}
	if _, err := r.ChooseVariant("tok-1", "cups", 1, kept[0].Commit, "Owner"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("an old variant was chosen: %v", err)
	}
	putSet(t, r, "tok-2", "cups")
	if actors, err := r.VariantActors("cups"); err != nil || len(actors) != 1 || actors[0] != "tok-2" {
		t.Fatalf("%v %v", actors, err)
	}
}

func TestAtMostAHundredSetsWait(t *testing.T) {
	t.Parallel()
	r := skills.MemoryRepo(func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) })
	for i := range 100 {
		putSet(t, r, "tok-1", fmt.Sprintf("m%d", i))
	}
	work, err := r.WorkingTree("tok-1", "one-more")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutVariants("tok-1", "one-more", "", work, []string{"a"}, []scripthost.Files{{"index.tsx": "x"}}, []json.RawMessage{json.RawMessage(`{}`)}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("a 101st set: %v", err)
	}
	putSet(t, r, "tok-1", "m7")
}
