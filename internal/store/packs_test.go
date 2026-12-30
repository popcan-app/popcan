package store

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAPackVersionKeepsTheFirstBytesSeen(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	see := func(source string, version int64, digest string, at int64) {
		t.Helper()
		did(t, q.PackSeen(ctx, db.PackSeenParams{Source: source, Pack: "notes", Version: version, Digest: digest, SeenAt: at}))
	}
	see("s1", 9, "a", 10)
	see("s1", 9, "b", 20)
	see("s1", 10, "c", 30)
	see("s2", 11, "d", 40)
	row := must[db.PackSeen](t)
	if p := row(q.PackSeenGet(ctx, db.PackSeenGetParams{Source: "s1", Pack: "notes", Version: 9})); p.Digest != "a" || p.SeenAt != 10 {
		t.Fatalf("%+v", p)
	}
	if p := row(q.PackSeenNewest(ctx, db.PackSeenNewestParams{Source: "s1", Pack: "notes"})); p.Version != 10 {
		t.Fatalf("%+v", p)
	}
	did(t, q.PackSeenForget(ctx, "s1"))
	_, err := q.PackSeenNewest(ctx, db.PackSeenNewestParams{Source: "s1", Pack: "notes"})
	none(t, err)
	row(q.PackSeenGet(ctx, db.PackSeenGetParams{Source: "s2", Pack: "notes", Version: 11}))
}

func TestANewVersionOfAPackKeepsWhenItWasAdded(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	p := db.PackPutParams{ID: "notes", Source: "s1", SourceName: "Ann", Version: 1, Digest: "a", Header: "{}", State: "added", AddedAt: 10, UpdatedAt: 10}
	did(t, q.PackPut(ctx, p))
	p.Version, p.Digest, p.AddedAt, p.UpdatedAt = 2, "b", 20, 20
	did(t, q.PackPut(ctx, p))
	if got := must[db.Pack](t)(q.PackGet(ctx, "notes")); got.Version != 2 || got.Digest != "b" || got.AddedAt != 10 || got.UpdatedAt != 20 {
		t.Fatalf("%+v", got)
	}
}

func TestASourceReadAgainHasNoErrorLeft(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	n := must[int64](t)
	in := db.PackSourceCreateParams{ID: "s1", Name: "Ann", Address: "https://git.example.org/ann/packs", Access: "public", CreatedAt: 10}
	did(t, q.PackSourceCreate(ctx, in))
	in.ID, in.Name = "s2", "Bob"
	if err := q.PackSourceCreate(ctx, in); err == nil {
		t.Fatal("one address twice")
	}
	if n(q.PackSourceErrorSet(ctx, db.PackSourceErrorSetParams{Error: "missing", ID: "s1"})) != 1 || n(q.PackSourceRead(ctx, db.PackSourceReadParams{CommitHash: "c1", ReadAt: 20, ID: "s1"})) != 1 {
		t.Fatal("not written")
	}
	if s := must[db.PackSource](t)(q.PackSourceGet(ctx, "s1")); s.Error != "" || s.CommitHash != "c1" || s.ReadAt != 20 {
		t.Fatalf("%+v", s)
	}
}

func TestASettingThatWentAwayComesBackWithItsValue(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	n := must[int64](t)
	for _, name := range []string{"branch", "sender"} {
		did(t, q.SkillSettingPut(ctx, db.SkillSettingPutParams{Slug: "notes", Name: name, Value: `"x"`}))
		if n(q.SkillSettingGone(ctx, db.SkillSettingGoneParams{Now: 100, Slug: "notes", Name: name})) != 1 {
			t.Fatal("not marked")
		}
	}
	if n(q.SkillSettingGone(ctx, db.SkillSettingGoneParams{Now: 200, Slug: "notes", Name: "branch"})) != 0 {
		t.Fatal("the time it went moved on")
	}
	if n(q.SkillSettingBack(ctx, db.SkillSettingBackParams{Slug: "notes", Name: "branch"})) != 1 || n(q.SkillSettingsPrune(ctx, 101)) != 1 {
		t.Fatal("only what is still gone may be deleted")
	}
	if got := must[[]db.SkillSetting](t)(q.SkillSettingList(ctx, "notes")); len(got) != 1 || got[0].Name != "branch" || got[0].Value != `"x"` {
		t.Fatalf("%+v", got)
	}
}
