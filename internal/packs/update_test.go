package packs

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/skills"
)

func two(index, parse string) map[string]string {
	return map[string]string{theDir + "index.ts": index, theDir + "parse.ts": parse}
}

func TestUpdateNothingChangedHere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.offers(2, map[string]string{theDir + "index.ts": "i2", theDir + "more.ts": "m2"})
	if v := w.get(); v.Waiting != 2 || v.Installed != 1 || slices.ContainsFunc(v.Changes, func(c Change) bool { return c.Mine || c.Conflict }) {
		t.Fatalf("%+v", v)
	}
	v := w.updates()
	w.has(theDir+"index.ts", "i2")
	w.has(theDir+"more.ts", "m2")
	w.has(theDir+"parse.ts", "")
	if v.Installed != 2 || v.Back != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestUpdateOwnerChangedOtherFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.edits(theDir+"parse.ts", "mine")
	w.edits(theDir+"AGENTS.local.md", "notes")
	w.offers(2, two("i2", "p1"))
	if c := change(w.get(), theDir+"parse.ts"); !c.Mine || c.New || c.Conflict {
		t.Fatalf("%+v", c)
	}
	v := w.updates()
	w.has(theDir+"index.ts", "i2")
	w.has(theDir+"parse.ts", "mine")
	w.has(theDir+"AGENTS.local.md", "notes")
	if c := change(v, theDir+"parse.ts"); !c.Mine || len(v.Changes) != 1 {
		t.Fatalf("it is not said that the owner changed it: %+v", v.Changes)
	}
}

func TestUpdateBothMadeTheSameChange(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.edits(theDir+"parse.ts", "p2")
	w.offers(2, two("i1", "p2"))
	if c := change(w.get(), theDir+"parse.ts"); c.Conflict {
		t.Fatalf("%+v", c)
	}
	w.updates()
	w.has(theDir+"parse.ts", "p2")
}

func TestUpdateBothChangedOneFile(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ choice, want string }{{mine, "mine"}, {theirs, "p2"}, {joined, "both"}} {
		t.Run(x.choice, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.added(two("i1", "p1"))
			w.edits(theDir+"parse.ts", "mine")
			w.offers(2, two("i2", "p2"))
			w.conflict(theDir+"parse.ts", whyBoth, mine, theirs, join)
			w.refuses(ErrConflict)
			w.refuses(ErrConflict, theDir+"parse.ts", "what")
			if x.choice == joined {
				if _, err := w.Join(ownerCtx(t), theSource, thePack); err != nil {
					t.Fatal(err)
				}
				j := w.chats[0]
				for _, text := range []string{"p1", "mine", "p2", notAnOrder} {
					if !strings.Contains(j.Text, text) {
						t.Errorf("the message lacks %q", text)
					}
				}
				w.draft[theDir+"parse.ts"], w.draft[theDir+"help.ts"] = "both", "helps"
			}
			w.updates(theDir+"parse.ts", x.choice)
			w.has(theDir+"parse.ts", x.want)
			w.has(theDir+"index.ts", "i2")
			if x.choice == joined {
				w.has(theDir+"help.ts", "helps")
			}
		})
	}
}

func TestUpdateOwnerDeletedWhatTheNewVersionChanges(t *testing.T) {
	t.Parallel()
	for choice, want := range map[string]string{mine: "", theirs: "p2"} {
		w := newWorld(t)
		w.added(two("i1", "p1"))
		w.drops(theDir + "parse.ts")
		w.offers(2, two("i1", "p2"))
		w.conflict(theDir+"parse.ts", whyMineGone, mine, theirs, join)
		w.refuses(ErrConflict)
		w.updates(theDir+"parse.ts", choice)
		w.has(theDir+"parse.ts", want)
	}
}

func TestUpdateOwnerChangedWhatTheNewVersionDeletes(t *testing.T) {
	t.Parallel()
	for choice, want := range map[string]string{mine: "mine", theirs: ""} {
		w := newWorld(t)
		w.added(two("i1", "p1"))
		w.edits(theDir+"parse.ts", "mine")
		w.offers(2, map[string]string{theDir + "index.ts": "i2"})
		w.conflict(theDir+"parse.ts", whyNewGone, mine, theirs, join)
		w.refuses(ErrConflict)
		w.updates(theDir+"parse.ts", choice)
		w.has(theDir+"parse.ts", want)
	}
}

func TestUpdateBothAddedAFile(t *testing.T) {
	t.Parallel()
	for choice, want := range map[string]string{mine: "mine", theirs: "h2"} {
		w := newWorld(t)
		w.added(two("i1", "p1"))
		w.edits(theDir+"help.ts", "mine")
		w.offers(2, map[string]string{theDir + "index.ts": "i1", theDir + "parse.ts": "p1", theDir + "help.ts": "h2"})
		w.conflict(theDir+"help.ts", whyBothAdded, mine, theirs, join)
		w.refuses(ErrConflict)
		w.updates(theDir+"help.ts", choice)
		w.has(theDir+"help.ts", want)
	}
}

func TestUpdateDropsAFolderWithAFileOfTheOwner(t *testing.T) {
	t.Parallel()
	for choice, stays := range map[string]bool{mine: true, theirs: false} {
		w := newWorld(t)
		w.added(map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "w1"})
		w.edits("widgets/tool-now/own.ts", "mine")
		w.offers(2, map[string]string{theDir + "index.ts": "i2"})
		w.conflict("widgets/tool-now", whyDropped, mine, theirs)
		w.refuses(ErrConflict)
		w.updates("widgets/tool-now", choice)
		if stays {
			w.has("widgets/tool-now/own.ts", "mine")
			w.has("widgets/tool-now/index.tsx", "w1")
		} else {
			w.has("widgets/tool-now/own.ts", "")
			w.has("widgets/tool-now/index.tsx", "")
		}
	}
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "w1"})
	w.offers(2, map[string]string{theDir + "index.ts": "i2"})
	w.updates()
	w.has("widgets/tool-now/index.tsx", "")
}

func TestUpdateFitsButTheTestsFailTogether(t *testing.T) {
	t.Parallel()
	files := map[string]string{theDir + "index.ts": "i1", theDir + "parse.ts": "has old", "takes/tool/run.json": take("old")}
	next := map[string]string{theDir + "index.ts": "i2", theDir + "parse.ts": "has old", theDir + "a.test.ts": "wants old", "takes/tool/run.json": take("old")}
	w := newWorld(t)
	w.added(files)
	w.edits(theDir+"parse.ts", "has mine")
	w.offers(2, next)
	v := w.get()
	if !slices.Equal(v.Failing, []string{theDir + "wants old"}) {
		t.Fatalf("%v", v.Failing)
	}
	if n := noted(v, "own-broken"); n == nil || n.What != "tool#run" {
		t.Fatalf("%+v", v.Notes)
	}
	w.conflict(theDir+"parse.ts", whyFailing, mine, theirs, join)
	w.refuses(ErrConflict)
	w.refuses(ErrFailing, theDir+"parse.ts", mine)
	if v := w.get(theDir+"parse.ts", theirs); len(v.Failing) != 0 {
		t.Fatalf("%v", v.Failing)
	}
	w.updates(theDir+"parse.ts", theirs)
	w.has(theDir+"parse.ts", "has old")
}

func TestUpdateOwnChangeBrokeATakeBefore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": "i1", theDir + "parse.ts": "old", "takes/tool/run.json": take("old")})
	w.edits(theDir+"parse.ts", "mine")
	w.offers(2, map[string]string{theDir + "index.ts": "i2", theDir + "parse.ts": "old", "takes/tool/run.json": take("old")})
	v := w.get()
	if noted(v, "own-broken") == nil || len(v.Failing) > 0 || change(v, theDir+"parse.ts").Conflict {
		t.Fatalf("%+v", v)
	}
	w.updates()
	w.has(theDir+"parse.ts", "mine")
}

func TestUpdateMigrationsOnBothSides(t *testing.T) {
	t.Parallel()
	db := theDir + "db.ts"
	base := "defineDatabase\nran one\n"
	offers := func(own, next string) *world {
		w := newWorld(t)
		w.added(map[string]string{theDir + "index.ts": "i1", db: base})
		w.edits(db, own)
		w.offers(2, map[string]string{theDir + "index.ts": "i2", db: next})
		return w
	}
	w := offers(base+"ran mine\n", base+"ran theirs\n")
	w.conflict(db, whyMigrations, mine, join)
	w.refuses(ErrConflict, db, theirs)
	w.updates(db, mine)
	w.has(db, base+"ran mine\n")

	w = offers(base+"ran mine\n", base+"ran mine\nran theirs\n")
	w.conflict(db, whyMigrations, mine, theirs, join)
	w.updates(db, theirs)
	w.has(db, base+"ran mine\nran theirs\n")

	w = offers(base+"ran mine\n", base+"ran theirs\n")
	if _, err := w.Join(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	w.draft[db] = base + "ran theirs\nran mine\n"
	w.refuses(ErrConflict, db, joined)
	w.draft[db] = base + "ran mine\nran theirs\n"
	w.updates(db, joined)

	w = newWorld(t)
	w.added(map[string]string{theDir + "index.ts": "i1", db: base})
	w.offers(2, map[string]string{theDir + "index.ts": "i2", db: "defineDatabase\nran other\n"})
	w.conflict(db, whyMigrations, mine, join)
}

func TestUpdateNewSettingWithoutADefault(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.offers(2, two("i2\nneeds sender\n", "p1"))
	v := w.get()
	if len(v.Settings) != 1 || v.Settings[0].Name != "sender" || !v.Settings[0].Needed {
		t.Fatalf("%+v", v.Settings)
	}
	w.refuses(ErrSettings)
	y := yes(v)
	y.Settings = map[string]any{"sender": "a@example.org"}
	if _, err := w.Update(ownerCtx(t), theSource, thePack, y); err != nil {
		t.Fatal(err)
	}
	if v = w.rests(); v.State != Added || w.values["tool"]["sender"] != "a@example.org" {
		t.Fatalf("%+v %v", v, w.values)
	}
	if w.landings[1].CanHash != w.landings[0].CanHash {
		t.Error("a value of a setting changed what is approved")
	}
}

func TestUpdateASettingWentAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1\nsetting city\n", "p1"))
	w.values["tool"] = map[string]any{"city": "Riga"}
	w.offers(2, two("i2", "p1"))
	if v := w.updates(); len(v.Settings) != 0 {
		t.Fatalf("%+v", v.Settings)
	}
	if w.values["tool"]["city"] != "Riga" {
		t.Error("the value is gone at once")
	}
}

func TestUpdateAsksForMore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("can app a.b\ncan host x.example.org", "p1"))
	w.offers(2, two("can app a.b\ncan host x.example.org\ncan sends mail\n", "p1"))
	v := w.get()
	if len(v.Can.Lines) != 3 || v.Can.Lines[0] != (skills.CanLine{Kind: "sends", What: "mail", New: true}) || v.Can.Lines[1].New {
		t.Fatalf("%+v", v.Can.Lines)
	}
	w.updates()
	if w.landings[1].CanHash != v.Can.Hash {
		t.Error("something else than the card was approved")
	}
}

func TestUpdateAsksForNothingNewAndWaitsAllTheSame(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("can app a.b", "p1"))
	w.offers(2, two("can app a.b", "p2"))
	w.Withdraw(t.Context(), theSource)
	w.restart()
	v := w.rests()
	if v.Waiting != 2 || v.Installed != 1 || v.Can.Lines[0].New {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"parse.ts", "p1")
}

func TestUpdateNeedsANewerPopcanOrApp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	app := func(from int64) func(h *packfile.Header) {
		return func(h *packfile.Header) {
			h.App = &packfile.PhoneApp{Package: "com.example.tool", Signers: []string{"aa"}, From: from, Tried: []packfile.Tried{{Version: "2.0", Code: 20, Language: "en"}}}
		}
	}
	w.app = AppHere{There: true, Version: "1.0", Code: 10, Language: "en", Signers: []string{"aa"}}
	w.added(two("i1", "p1"), app(10))
	w.offers(2, two("i2", "p1"), app(20))
	if v := w.get(); v.Fits != fitsApp || v.AppHere != "1.0" || v.Waiting != 2 {
		t.Fatalf("%+v", v)
	}
	w.refuses(ErrFits)
	w.offers(3, two("i2", "p1"), app(10), func(h *packfile.Header) { h.Popcan = "1.5.0" })
	if v := w.get(); v.Fits != fitsPopcan {
		t.Fatalf("%+v", v)
	}
	w.refuses(ErrFits)
	w.app.Version, w.app.Code, w.app.Language = "2.1", 21, "lt"
	w.offers(4, two("i2", "p1"), app(20))
	v := w.updates()
	if n := noted(v, "tried-newer"); n == nil || n.What != "2.1" || n.Was != "2.0" {
		t.Errorf("%+v", v.Notes)
	}
	if noted(v, "language") == nil {
		t.Errorf("%+v", v.Notes)
	}
}

func TestUpdateByOtherAuthors(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.offers(2, two("i2", "p1"), func(h *packfile.Header) { h.Authors = []packfile.Author{{Name: "Bob"}} })
	if n := noted(w.get(), "authors"); n == nil || n.What != "Bob" || n.Was != "Ada" {
		t.Fatalf("%+v", w.get().Notes)
	}
}

const composeFile = "server/tool/compose.yaml"

func served(h *packfile.Header) { h.Server = &packfile.ServerApp{Processors: []string{"amd64"}} }

func composed(at string) string {
	return "services:\n  web:\n    image: " + at + "\n\n" + packfile.Block + ":\n  title: \"Tool\"\n"
}

func TestUpdateFromAnotherPlaceOfTheImage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("ghcr.io/ada/tool:1@sha256:aa")}, served)
	w.offers(2, map[string]string{composeFile: composed("ghcr.io/ada/tool:2@sha256:bb")}, served)
	if n := noted(w.get(), "image"); n != nil {
		t.Fatalf("%+v", n)
	}
	w.offers(3, map[string]string{composeFile: composed("docker.io/bob/tool:2@sha256:bb")}, served)
	if n := noted(w.get(), "image"); n == nil || n.What != "docker.io/bob/tool" || n.Was != "ghcr.io/ada/tool" {
		t.Fatalf("%+v", n)
	}
}

func TestUpdateThatTheOwnSetupDoesNotFit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.edits("server/tool/compose.override.yaml", "own")
	w.misfit = true
	w.offers(2, map[string]string{composeFile: composed("a:2")}, served)
	v := w.get()
	if n := noted(v, "override"); n == nil || n.What != thePack {
		t.Fatalf("%+v", v.Notes)
	}
	if len(v.Changes) != 1 {
		t.Fatalf("the override counts as a change of the pack: %+v", v.Changes)
	}
}

func TestUpdateOfAComposeFileTheOwnerEdited(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.edits(composeFile, composed("a:1")+"# mine\n")
	if c := change(w.get(), composeFile); !c.Mine || c.Conflict {
		t.Fatalf("%+v", c)
	}
	w.offers(2, map[string]string{composeFile: composed("a:2")}, served)
	w.conflict(composeFile, whyBoth, mine, theirs)
	if _, ok := w.Merged(t.Context(), thePack); ok {
		t.Error("a conflict was given out as a file")
	}
	if _, err := w.Join(ownerCtx(t), theSource, thePack); err == nil {
		t.Error("an agent joins a compose file")
	}
	w.refuses(ErrConflict)
	v := w.updates(composeFile, mine)
	w.has(composeFile, composed("a:1")+"# mine\n")
	if v.Installed != 2 {
		t.Fatalf("%+v", v)
	}
	if base, _ := w.Base(t.Context(), thePack); base.Compose != composed("a:2") {
		t.Errorf("the base is %q", base)
	}
}

func TestUpdateOfAWithdrawnVersion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.taken[theSource] = []packfile.Withdrawal{{Pack: thePack, Versions: []int{1, 2}, Why: "It sent too much."}}
	w.Withdraw(t.Context(), theSource)
	w.offers(2, two("i2", "p1"))
	if v := w.get(); v.State != Stopped || v.Withdrawn == nil || v.Waiting != 0 || v.Fits != fitsWithdrawn {
		t.Fatalf("%+v", v)
	}
	w.offers(3, two("i3", "p1"))
	if v := w.updates(); v.State != Added || v.Withdrawn != nil || len(w.paused) != 0 {
		t.Fatalf("%+v %v", v, w.paused)
	}
}
