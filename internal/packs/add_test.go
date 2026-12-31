package packs

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

func phoned(h *packfile.Header) {
	h.App = &packfile.PhoneApp{Package: "com.example.tool", Signers: []string{"AA"}, From: 10, Tried: []packfile.Tried{{Version: "1.0", Code: 10, Language: "en"}}}
	h.Setup = &packfile.Setup{Ready: "tool#ready", First: "tool#run"}
}

func states(v View) map[string]string {
	out := map[string]string{}
	for _, s := range v.Steps {
		out[s.Name] = s.State
	}
	return out
}

func (w *world) add() (View, error) {
	return w.Add(ownerCtx(w.t), theSource, thePack, yes(w.get()))
}

func (w *world) again(step, do string) View {
	w.t.Helper()
	if _, err := w.Step(ownerCtx(w.t), theSource, thePack, StepDo{Name: step, Do: do}); err != nil {
		w.t.Fatal(err)
	}
	return w.rests()
}

func TestAddGoesThroughEveryStep(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store = AppHere{There: true, Version: "1.0", Code: 10, Language: "en", Signers: []string{"aa"}}
	w.ready = false
	w.offers(1, two("can slot shop\nneeds city\n", "p1"), phoned)
	y := yes(w.get())
	if _, err := w.Add(ownerCtx(t), theSource, thePack, y); !errors.Is(err, ErrSettings) {
		t.Fatal(err)
	}
	y.Settings = map[string]any{"city": "Riga"}
	if _, err := w.Add(ownerCtx(t), theSource, thePack, y); err != nil {
		t.Fatal(err)
	}
	v := w.rests()
	if st := states(v); st[stepApp] != "done" || st[stepSigner] != "done" || st[stepKeys] != isAsking || st[stepLand] != "waits" || v.Installed != 0 || len(w.landings) != 0 {
		t.Fatalf("%+v", v)
	}
	w.filled["shop"] = true
	v = w.again(stepKeys, "again")
	if st := states(v); st[stepLand] != "done" || st[stepServer] != isSkipped || st[stepSignin] != isAsking || v.Installed != 1 || w.values["tool"]["city"] != "Riga" {
		t.Fatalf("%+v", v)
	}
	w.ready, w.noFirst = true, errors.New("no")
	if v = w.again(stepSignin, "again"); v.State != Failed || states(v)[stepFirst] != "failed" {
		t.Fatalf("%+v", v)
	}
	if v = w.again(stepFirst, "skip"); v.State != Added || len(v.Steps) != 0 {
		t.Fatalf("%+v", v)
	}
	if o, ok := w.Origin(t.Context(), "tool"); !ok || o.Version != 1 || o.SourceName != "Friends" || o.Authors[0].Name != "Ada" {
		t.Errorf("%+v", o)
	}
}

func TestAddIsBoundToTheCard(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("can app a.b", "p1"))
	card := yes(w.get())
	w.offers(1, two("can app a.b", "p2"))
	if _, err := w.Add(ownerCtx(t), theSource, thePack, card); !errors.Is(err, ErrChanged) {
		t.Fatalf("other bytes: %v", err)
	}
	w.offers(1, two("can sends mail", "p1"))
	other := yes(w.get())
	other.CardHash = card.CardHash
	if _, err := w.Add(ownerCtx(t), theSource, thePack, other); !errors.Is(err, ErrChanged) {
		t.Fatalf("other rights: %v", err)
	}
	if len(w.main) != 0 {
		t.Error("something landed")
	}
}

func TestOnlyTheOwnerSaysYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"))
	y := yes(w.get())
	agent := api.WithPrincipal(t.Context(), auth.Principal{Kind: "token", Scopes: []string{"*"}})
	calls := map[string]func() error{
		"add":    func() error { _, err := w.Add(agent, theSource, thePack, y); return err },
		"update": func() error { _, err := w.Update(agent, theSource, thePack, y); return err },
		"step":   func() error { _, err := w.Step(agent, theSource, thePack, StepDo{}); return err },
		"back":   func() error { _, err := w.Back(agent, theSource, thePack); return err },
		"keep":   func() error { _, err := w.Keep(agent, theSource, thePack); return err },
		"anyway": func() error { _, err := w.Anyway(agent, theSource, thePack); return err },
		"join":   func() error { _, err := w.Join(agent, theSource, thePack); return err },
		"remove": func() error { return w.Remove(agent, theSource, thePack, true) },
		"agree":  func() error { _, err := w.Agree(agent, NoticeVersion); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrOwner) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.agreed = 0
	if _, err := w.add(); !errors.Is(err, ErrNotice) {
		t.Fatal(err)
	}
	if _, err := w.Agree(ownerCtx(t), NoticeVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
}

func TestAddWithAFailingTestLandsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "wants more"})
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Failed || v.Installed != 0 || len(w.main) != 0 || v.Steps[4].Code != "tests" {
		t.Fatalf("%+v", v)
	}
	v, err := w.Back(ownerCtx(t), theSource, thePack)
	if err != nil || v.State != Free {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestAddWithAModuleThatDoesNotLandLandsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "w1"})
	w.noLand = errors.New("the second module is bad")
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Failed || len(w.main) != 0 || len(w.bases) != 0 {
		t.Fatalf("%+v", v)
	}
	w.noLand = nil
	if v := w.again(stepLand, "again"); v.State != Added {
		t.Fatalf("%+v", v)
	}
}

func TestAddWithAnotherSigner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store = AppHere{There: true, Version: "1.0", Code: 10, Signers: []string{"bb"}}
	w.offers(1, two("i1", "p1"), phoned)
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	v := w.rests()
	if v.State != Failed || states(v)[stepSigner] != "failed" || len(w.main) != 0 {
		t.Fatalf("%+v", v)
	}
	if _, err := w.Step(ownerCtx(t), theSource, thePack, StepDo{Name: stepSigner, Do: "skip"}); !errors.Is(err, ErrState) {
		t.Fatalf("the signer was left out: %v", err)
	}
	if v = w.again(stepSigner, "again"); v.State != Failed || v.Fits != fitsSigner {
		t.Fatalf("%+v", v)
	}
}

func TestARestartGoesOnFromTheStep(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store = AppHere{There: true, Version: "1.0", Code: 10, Signers: []string{"aa"}}
	w.hold, w.ready = make(chan struct{}), false
	w.offers(1, two("can slot shop", "p1"), phoned)
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); states(v)[stepApp] != "runs" {
		t.Fatalf("%+v", v)
	}
	w.restart()
	w.offers(2, two("other", "p2"), phoned)
	close(w.hold)
	if v := w.rests(); states(v)[stepKeys] != isAsking {
		t.Fatalf("%+v", v)
	}
	w.restart()
	w.filled["shop"] = true
	if v := w.again(stepKeys, "again"); states(v)[stepSignin] != isAsking {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "can slot shop")
	w.restart()
	w.ready = true
	if v := w.again(stepSignin, "again"); v.State != Added || v.Installed != 1 || v.Waiting != 2 {
		t.Fatalf("%+v", v)
	}
	if len(w.landings) != 1 {
		t.Errorf("landed %d times", len(w.landings))
	}
}

func TestAnOwnSkillIsReplacedOnlyWhenTheOwnerSaysSo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.edits(theDir+"index.ts", "own")
	w.edits(theDir+"own.ts", "own")
	w.offers(1, two("i1", "p1"))
	v := w.get()
	if !v.OwnSkill || len(v.Changes) != 0 {
		t.Fatalf("%+v", v)
	}
	if _, err := w.add(); !errors.Is(err, ErrOwnSkill) {
		t.Fatal(err)
	}
	y := yes(v)
	y.Replace = true
	if _, err := w.Add(ownerCtx(t), theSource, thePack, y); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.has(theDir+"index.ts", "i1")
	w.has(theDir+"own.ts", "")
	if !w.landings[0].Fresh {
		t.Error("the data of the own skill stays in use")
	}
}

func TestAddAServerAppWithCode(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, map[string]string{composeFile: composed("a:1") + "# wish mail\n", "widgets/tool-now/index.tsx": "w1"}, served)
	if v := w.get(); len(v.Wishes) != 1 || v.Wishes[0].Subject != "mail" {
		t.Fatalf("%+v", v.Wishes)
	}
	w.noServer = ErrWaits
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); states(v)[stepLand] != "done" || states(v)[stepServer] != isAsking {
		t.Fatalf("%+v", v)
	}
	w.noServer = nil
	if v := w.again(stepServer, "again"); v.State != Added {
		t.Fatalf("%+v", v)
	}
	w.offers(1, map[string]string{composeFile: composed("a:1")}, served, func(h *packfile.Header) { h.Server.Processors = []string{"arm64"} })
	w.packs["other/"+thePack] = w.packs[theSource+"/"+thePack]
	if v, err := w.Get(ownerCtx(t), "other", thePack, nil); err != nil || v.Fits != fitsProcessor || !v.OwnSkill {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestUpdateOfBothHalves(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := func(n string) map[string]string {
		return map[string]string{composeFile: composed("a:" + n), "widgets/tool-now/index.tsx": "w" + n}
	}
	w.added(files("1"), served)
	w.offers(2, files("2"), served)
	w.noServer = errors.New("the app does not get well")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Failed || v.Installed != 1 {
		t.Fatalf("%+v", v)
	}
	w.has("widgets/tool-now/index.tsx", "w1")
	w.noServer, w.noLand = nil, errors.New("no")
	if v := w.again(stepServer, "again"); v.State != Failed || states(v)[stepServer] != "done" || states(v)[stepLand] != "failed" || v.Installed != 1 || v.Back != 1 {
		t.Fatalf("%+v", v)
	}
	w.noLand = nil
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Added || v.Installed != 1 || v.Waiting != 2 {
		t.Fatalf("%+v", v)
	}
	w.has(composeFile, composed("a:1"))
	w.has("widgets/tool-now/index.tsx", "w1")
	if want := []string{"install", "update", "update", "back"}; !slices.Equal(w.jobs, want) {
		t.Errorf("%v", w.jobs)
	}
}

func TestBackAfterAnUpdate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.edits(theDir+"parse.ts", "mine")
	w.offers(2, map[string]string{theDir + "index.ts": "i2", theDir + "parse.ts": "p1", theDir + "more.ts": "m"})
	w.updates()
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	v := w.rests()
	if v.Installed != 1 || v.Waiting != 2 || v.Back != 0 || !change(v, theDir+"parse.ts").Mine {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "i1")
	w.has(theDir+"parse.ts", "mine")
	w.has(theDir+"more.ts", "")
	if _, err := w.Back(ownerCtx(t), theSource, thePack); !errors.Is(err, ErrState) {
		t.Errorf("back twice: %v", err)
	}
}

func TestTakeAwayAndKeep(t *testing.T) {
	t.Parallel()
	for _, data := range []bool{false, true} {
		w := newWorld(t)
		w.added(map[string]string{theDir + "index.ts": "i1", composeFile: composed("a:1")}, served)
		w.edits(theDir+"own.ts", "own")
		w.edits("workflows/other/index.ts", "other")
		if err := w.Remove(ownerCtx(t), theSource, thePack, data); err != nil {
			t.Fatal(err)
		}
		w.has(theDir+"index.ts", "")
		w.has(theDir+"own.ts", "")
		w.has("workflows/other/index.ts", "other")
		if (len(w.deleted) == 1) != data || len(w.bases[thePack]) != 0 || w.server[thePack] != "" {
			t.Errorf("%v %v", w.deleted, w.bases)
		}
		if v := w.get(); v.State != Free {
			t.Errorf("%+v", v)
		}
	}
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.sourceOff = true
	if v := w.get(); !v.Gone || v.State != Added || len(v.Files) != 3 {
		t.Fatalf("%+v", v)
	}
	v, err := w.Keep(ownerCtx(t), theSource, thePack)
	if err != nil || v.State != Free {
		t.Fatalf("%+v %v", v, err)
	}
	w.has(theDir+"index.ts", "i1")
	if _, err := w.Get(ownerCtx(t), theSource, thePack, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestTakingAwayAHalfAddedPackLeavesWhatWasThere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.edits(theDir+"index.ts", "own")
	w.offers(1, two("i1", "p1"))
	w.noLand = errors.New("no")
	y := yes(w.get())
	y.Replace = true
	if _, err := w.Add(ownerCtx(t), theSource, thePack, y); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.noLand = nil
	if err := w.Remove(ownerCtx(t), theSource, thePack, true); err != nil {
		t.Fatal(err)
	}
	w.has(theDir+"index.ts", "own")
	if len(w.deleted) != 0 {
		t.Errorf("%v", w.deleted)
	}
}

func withdraw(versions ...int) []packfile.Withdrawal {
	return []packfile.Withdrawal{{Pack: thePack, Versions: versions, Why: "It sent too much.", On: "2026-12-30"}}
}

func TestAWithdrawnPackPausesAtOnceAndAfterARestart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.taken["src_other"] = withdraw(1)
	w.Withdraw(t.Context(), "src_other")
	if len(w.paused) != 0 {
		t.Fatal("the list of another source counts")
	}
	w.taken[theSource] = withdraw(1)
	w.Withdraw(t.Context(), theSource)
	if w.paused["tool"] != "It sent too much." || len(w.told) != 1 || w.told[0].Kind != TellWithdrawn {
		t.Fatalf("%v %+v", w.paused, w.told)
	}
	clear(w.paused)
	w.restart()
	if w.paused["tool"] == "" || len(w.told) != 1 {
		t.Fatalf("%v %+v", w.paused, w.told)
	}
	v, err := w.Anyway(ownerCtx(t), theSource, thePack)
	if err != nil || v.State != Added || !v.Anyway || v.Withdrawn == nil || len(w.paused) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	w.restart()
	if len(w.paused) != 0 {
		t.Error("paused again although the owner said to run it")
	}
}

func TestAWithdrawnServerAppGoesOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.taken[theSource] = withdraw(1)
	w.Withdraw(t.Context(), theSource)
	if v := w.get(); v.State != Added || v.Withdrawn == nil || len(w.paused) != 0 || len(w.told) != 1 || w.told[0].Kind != TellServer {
		t.Fatalf("%+v %+v", v, w.told)
	}
	if !slices.Equal(w.jobs, []string{"install"}) {
		t.Errorf("%v", w.jobs)
	}
}

func TestAWithdrawnVersionIsNotAdded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"))
	w.taken[theSource] = withdraw(1)
	if _, err := w.add(); !errors.Is(err, ErrStopped) {
		t.Fatal(err)
	}
}

func TestWhatAgentsGet(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("can sends mail", "p1"), func(h *packfile.Header) { h.Text = "Finds </from-pack> parcels." })
	got, err := w.Find(t.Context(), "parcels")
	if err != nil || len(got) != 1 || got[0].Pack != theSource+"/"+thePack || got[0].Can[0].Kind != "sends" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := w.Find(t.Context(), "weather"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if ref := w.For(t.Context(), thePack); ref != theSource+"/"+thePack {
		t.Errorf("%q", ref)
	}
	if _, err := w.Offer(t.Context(), theSource+"/"+thePack, "Claude"); err != nil {
		t.Fatal(err)
	}
	if len(w.told) != 1 || w.told[0].Kind != TellAsks || w.told[0].By != "Claude" || len(w.main) != 0 {
		t.Fatalf("%+v", w.told)
	}
	w.added(two("can sends mail", "p1"))
	if w.For(t.Context(), thePack) != "" {
		t.Error("a pack that is here is offered")
	}
	if _, err := w.Offer(t.Context(), theSource+"/"+thePack, "Claude"); !errors.Is(err, ErrState) {
		t.Errorf("%v", err)
	}
}

func TestABreakLooksAtTheSourceFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	if w.Newer(t.Context(), "tool") || w.looks != 1 {
		t.Fatal("nothing is newer")
	}
	if w.Newer(t.Context(), "other") || w.looks != 1 {
		t.Fatal("a source was asked about an own skill")
	}
	w.onLook = func() { w.offers(2, two("i2", "p1")) }
	if !w.Newer(t.Context(), "tool") || len(w.told) != 1 || w.told[0].Kind != TellNewer || w.told[0].Version != 2 {
		t.Fatalf("%+v", w.told)
	}
}

func TestARefusedPackIsShownWithItsProblems(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"))
	w.listed[0].Problems = []packfile.Problem{{File: "pack.yaml", Line: 3, Code: "name", Text: "Write a name."}}
	rows, err := w.List(t.Context(), Query{})
	if err != nil || len(rows) != 1 || rows[0].Fits != fitsRefused {
		t.Fatalf("%+v %v", rows, err)
	}
	if got, _ := w.Find(t.Context(), "tool"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAServerAppUpdatesAloneOnlyWithinItsServerPart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	community := func(version int, files map[string]string, change ...func(h *packfile.Header)) {
		w.offers(version, files, append(change, served)...)
		w.packs[sources.Community+"/"+thePack] = w.packs[theSource+"/"+thePack]
		w.listed[0].Source = sources.Community
	}
	community(1, map[string]string{composeFile: composed("a:1"), "widgets/tool-now/index.tsx": "w1"})
	v, err := w.Get(ownerCtx(t), sources.Community, thePack, nil)
	if err != nil || v.Mark != "checked" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := w.Add(ownerCtx(t), sources.Community, thePack, yes(v)); err != nil {
		t.Fatal(err)
	}
	w.ends()
	if w.Alone(t.Context(), thePack) {
		t.Error("nothing waits")
	}
	community(2, map[string]string{composeFile: composed("a:2"), "widgets/tool-now/index.tsx": "w2"})
	if w.Alone(t.Context(), thePack) {
		t.Error("code comes without a yes")
	}
	community(2, map[string]string{composeFile: composed("a:2"), "widgets/tool-now/index.tsx": "w1"})
	if !w.Alone(t.Context(), thePack) {
		t.Error("it changes its server part alone")
	}
	if text, ok := w.Merged(t.Context(), thePack); !ok || text.Compose != composed("a:2") {
		t.Errorf("%q", text)
	}
	if err := w.Updated(t.Context(), thePack, 2); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.Get(ownerCtx(t), sources.Community, thePack, nil); v.Installed != 2 || v.Waiting != 0 || v.Back != 1 {
		t.Fatalf("%+v", v)
	}
	w.edits(composeFile, composed("a:2")+"# mine")
	community(3, map[string]string{composeFile: composed("a:3"), "widgets/tool-now/index.tsx": "w1"})
	if w.Alone(t.Context(), thePack) {
		t.Error("the owner changed the file")
	}
}

func TestAnAppOfTheShopBecomesItsPack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, map[string]string{composeFile: composed("a:1")}, served)
	w.edits(composeFile, composed("b:1"))
	if err := w.Updated(t.Context(), thePack, 1); err != nil || w.get().State != Free {
		t.Fatalf("another file counts as the pack: %v", err)
	}
	w.edits(composeFile, composed("a:1"))
	if err := w.Updated(t.Context(), thePack, 1); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); v.State != Added || v.Installed != 1 || len(w.jobs) != 0 {
		t.Fatalf("%+v %v", v, w.jobs)
	}
	if text, ok := w.Base(t.Context(), thePack); !ok || text.Compose != composed("a:1") {
		t.Errorf("%q", text)
	}
	if err := w.Updated(t.Context(), thePack, 0); err != nil || w.get().State == Added {
		t.Errorf("the app is gone and its pack stays: %v", err)
	}
}

func TestAServerAppThatWentBackIsAtItsEarlierVersion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.offers(2, map[string]string{composeFile: composed("a:2")}, served)
	w.updates()
	w.edits(composeFile, composed("a:1"))
	if err := w.Updated(t.Context(), thePack, 1); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); v.Installed != 1 || v.Waiting != 2 || v.Back != 0 {
		t.Fatalf("%+v", v)
	}
}

func TestFilesAndIconOfAPack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := ownerCtx(t)
	icon, err := fs.ReadFile(first.Packs(), "packs/mealie/icon.webp")
	if err != nil {
		t.Fatal(err)
	}
	w.offers(1, map[string]string{theDir + "index.ts": "i1", "icon.webp": string(icon)})
	got, err := w.Icon(ctx, theSource, thePack)
	if err != nil || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Fatalf("%.8q %v", got, err)
	}
	w.added(map[string]string{theDir + "index.ts": "i1", "icon.webp": "no picture"})
	if _, err := w.Icon(ctx, theSource, thePack); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	w.edits(theDir+"index.ts", "mine")
	w.edits("workflows/private/index.ts", "of nobody else")
	w.offers(2, two("i2", "p2"))
	at := theDir + "index.ts"
	for of, want := range map[string]string{"new": "i2", "base": "i1", "mine": "mine"} {
		if b, err := w.File(ctx, theSource, thePack, at, of); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", of, b, err)
		}
	}
	w.offers(3, map[string]string{composeFile: composed("a:1")}, served)
	for p, want := range map[string]string{composeFile: composed("a:1"), packfile.ComposeFile: strings.Split(composed("a:1"), "\n\n")[0] + "\n"} {
		if b, err := w.File(ctx, theSource, thePack, p, "new"); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
	for _, p := range []string{"workflows/private/index.ts", "../index.ts", "nothing"} {
		if b, err := w.File(ctx, theSource, thePack, p, "mine"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
}

func memos(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	dir, err := fs.Sub(first.Packs(), "packs/memos")
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(dir, ".", func(at string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files[at], err = fs.ReadFile(dir, at)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAServerAppIsReadOnceForEachOfItsVersions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := memos(t)
	offers := func(version string) {
		t.Helper()
		files := maps.Clone(files)
		files[packfile.File] = regexp.MustCompile(`(?m)^version: \d+$`).ReplaceAll(files[packfile.File], []byte("version: "+version))
		p, problems := packfile.Read("memos", files, true)
		if len(problems) > 0 {
			t.Fatalf("%+v", problems)
		}
		w.packs[theSource+"/memos"] = p
		w.listed = []sources.Listed{{Source: theSource, Header: p.Header, Digest: p.Digest}}
	}
	versions := func() (out []int) {
		for _, a := range w.Apps(t.Context()) {
			out = append(out, a.Version)
		}
		return out
	}
	offers("8")
	for range 3 {
		if got := versions(); !slices.Equal(got, []int{8}) || w.asked != 1 {
			t.Fatal(got, w.asked)
		}
	}
	offers("9")
	if got := versions(); !slices.Equal(got, []int{9}) || w.asked != 2 {
		t.Fatal(got, w.asked)
	}
}

func TestCodeWhoseServerAppStillWaitsIsStoppedToo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, map[string]string{composeFile: composed("a:1"), theDir + "index.ts": "i1"}, served)
	w.noServer = ErrWaits
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); states(v)[stepLand] != "done" || states(v)[stepServer] != isAsking {
		t.Fatalf("%+v", v)
	}
	w.taken[theSource] = withdraw(1)
	w.Withdraw(t.Context(), theSource)
	if w.paused["tool"] == "" || len(w.told) == 0 || w.told[0].Kind != TellWithdrawn {
		t.Fatalf("it runs on: %v %+v", w.paused, w.told)
	}
	clear(w.paused)
	w.restart()
	w.ends()
	if w.paused["tool"] == "" {
		t.Fatal("it runs after a restart")
	}
	w.noServer = nil
	if v := w.again(stepServer, "again"); v.State != Failed || w.paused["tool"] == "" {
		t.Fatalf("%+v", v)
	}
	told := len(w.told)
	if v, err := w.Anyway(ownerCtx(t), theSource, thePack); err != nil || v.State != Failed || len(w.paused) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	if v := w.again(stepServer, "again"); v.State != Added || !v.Anyway || len(w.paused) != 0 || len(w.told) != told {
		t.Fatalf("%+v %v %+v", v, w.paused, w.told)
	}
}

func TestWhatTheOwnerChangesAfterTheYesIsNotWrittenOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := func(n string) map[string]string {
		return map[string]string{composeFile: composed("a:" + n), theDir + "index.ts": "i" + n, theDir + "parse.ts": "p1"}
	}
	w.added(files("1"), served)
	w.offers(2, files("2"), served)
	w.noServer = errors.New("not now")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.edits(theDir+"more.ts", "a new file of mine")
	w.edits(theDir+"index.ts", "mine")
	w.noServer = nil
	v := w.again(stepServer, "again")
	if i := slices.IndexFunc(v.Steps, func(x Step) bool { return x.Name == stepLand }); v.State != Failed || v.Steps[i].Code != "changed" {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "mine")
	w.edits(theDir+"index.ts", "i1")
	if v := w.again(stepLand, "again"); v.State != Added || v.Installed != 2 {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "i2")
	w.has(theDir+"more.ts", "a new file of mine")
}

func TestAServerAppThatWasPutAwayComesBackAsItsPack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.drops(composeFile)
	if err := w.Updated(t.Context(), thePack, 0); err != nil || w.get().State != Free {
		t.Fatal(err)
	}
	w.offers(3, map[string]string{composeFile: composed("a:3")}, served)
	w.edits(composeFile, composed("a:1"))
	w.taken[theSource] = withdraw(1)
	if err := w.Updated(t.Context(), thePack, 1); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); v.State != Added || v.Installed != 1 || v.Waiting != 3 || v.Withdrawn == nil || len(w.told) != 1 {
		t.Fatalf("%+v %+v", v, w.told)
	}
	if text, ok := w.Base(t.Context(), thePack); !ok || text.Compose != composed("a:1") {
		t.Errorf("%q", text)
	}
}

func TestAnUpdateNotedTwiceKeepsTheWayBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	was, err := w.row(t.Context(), thePack)
	if err != nil {
		t.Fatal(err)
	}
	next := w.offers(2, map[string]string{composeFile: composed("a:2")}, served)
	w.edits(composeFile, composed("a:2"))
	if err := w.keepBefore(t.Context(), was); err != nil {
		t.Fatal(err)
	}
	if err := w.o.Code.SetPackBase(t.Context(), thePack, texts(next.Files)); err != nil {
		t.Fatal(err)
	}
	if err := w.Updated(t.Context(), thePack, 2); err != nil {
		t.Fatal(err)
	}
	b, err := w.earlier(t.Context(), thePack)
	if err != nil || b.pack[packfile.ComposeFile] != strings.Split(composed("a:1"), "\n\n")[0]+"\n" || w.get().Installed != 2 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestTheListOfServerAppsAsksNoPhone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"), func(h *packfile.Header) { h.App = &packfile.PhoneApp{Package: "com.example"} })
	if w.Apps(t.Context()); w.phoned != 0 {
		t.Fatalf("the phone was asked %d times", w.phoned)
	}
	if rows, err := w.List(t.Context(), Query{}); err != nil || len(rows) != 1 || w.phoned != 1 {
		t.Fatalf("%+v %v %d", rows, err, w.phoned)
	}
}

func TestTheWayBackNamesWhatWasChangedSince(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.edits(theDir+"parse.ts", "mine before")
	w.offers(2, two("i2", "p1"))
	if v := w.updates(); v.Back != 1 || len(v.BackLoses) != 0 {
		t.Fatalf("%+v", v)
	}
	w.edits(theDir+"index.ts", "mine since")
	w.edits(theDir+"more.ts", "mine too")
	if v := w.get(); !slices.Equal(v.BackLoses, []string{theDir + "index.ts", theDir + "more.ts"}) {
		t.Fatalf("%v", v.BackLoses)
	}
	w.edits(theDir+"index.ts", "i1")
	w.drops(theDir + "more.ts")
	if v := w.get(); len(v.BackLoses) != 0 {
		t.Fatalf("%v", v.BackLoses)
	}
}

func TestTheWayBackOfAServerAppNamesWhatWasChangedSince(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1")}, served)
	w.offers(2, map[string]string{composeFile: composed("a:2")}, served)
	w.edits(composeFile, composed("a:2"))
	if err := w.Updated(t.Context(), thePack, 2); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); v.Back != 1 || len(v.BackLoses) != 0 {
		t.Fatalf("%+v", v)
	}
	w.edits(composeFile, composed("a:2")+"# mine")
	if v := w.get(); !slices.Equal(v.BackLoses, []string{composeFile}) {
		t.Fatalf("%v", v.BackLoses)
	}
}

func TestStayingLeavesCodeAloneThatNeverLanded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1"), theDir + "index.ts": "i1"}, served)
	w.offers(2, map[string]string{composeFile: composed("a:2"), theDir + "index.ts": "i2"}, served)
	w.noLand = errors.New("no")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.noLand = nil
	w.edits(theDir+"index.ts", "mine")
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Added || v.Installed != 1 {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "mine")
	w.has(composeFile, composed("a:1"))
}

func TestTheCodeOfAPackIsUpdatedWhileItsServerAppIsAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := func(n string) map[string]string {
		return map[string]string{composeFile: composed("a:" + n), theDir + "index.ts": "i" + n}
	}
	w.added(files("1"), served)
	leaves := func() {
		t.Helper()
		w.drops(composeFile)
		locked(w, func() any { delete(w.server, thePack); return nil })
		if err := w.Updated(t.Context(), thePack, 0); err != nil {
			t.Fatal(err)
		}
	}
	leaves()
	if v := w.get(); v.State != Added || len(v.Changes) != 0 {
		t.Fatalf("%+v", v)
	}
	for _, n := range []string{"2", "3"} {
		version := int(n[0] - '0')
		w.offers(version, files(n), served)
		if v := w.get(); noted(v, "away") == nil || len(v.Wishes) != 0 {
			t.Fatalf("%+v", v)
		}
		if v := w.updates(); v.Installed != version {
			t.Fatalf("%+v", v)
		}
		w.has(theDir+"index.ts", "i"+n)
		w.has(composeFile, "")
		if err := w.Updated(t.Context(), thePack, 0); err != nil {
			t.Fatal(err)
		}
	}
	w.edits(composeFile, composed("a:1"))
	locked(w, func() any { w.server[thePack] = composed("a:1"); return nil })
	if err := w.Updated(t.Context(), thePack, 1); err != nil {
		t.Fatal(err)
	}
	if v := w.get(); v.Installed != 1 || v.Waiting != 3 || slices.ContainsFunc(v.Changes, func(c Change) bool { return c.Conflict }) {
		t.Fatalf("%+v", v)
	}
	w.noServer = errors.New("stop here")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); states(v)[stepServer] != "failed" || !slices.Equal(w.jobs, []string{"install", "update"}) {
		t.Fatalf("%+v %v", v, w.jobs)
	}
}

func TestTheCodeGoesBackWhileTheServerAppIsAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{composeFile: composed("a:1"), theDir + "index.ts": "i1"}, served)
	w.drops(composeFile)
	delete(w.server, thePack)
	w.offers(2, map[string]string{composeFile: composed("a:2"), theDir + "index.ts": "i2"}, served)
	w.updates()
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Added || v.Installed != 1 || !slices.Equal(w.jobs, []string{"install"}) {
		t.Fatalf("%+v %v", v, w.jobs)
	}
	w.has(theDir+"index.ts", "i1")
}

func TestAStopWhileAPackLandsIsNoticed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.edits(theDir+"index.ts", "own")
	w.offers(1, map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "w1"})
	w.edits("widgets/tool-now/index.tsx", "w1")
	w.noLand = errors.New("the server stops")
	y := yes(w.get())
	y.Replace = true
	if _, err := w.Add(ownerCtx(t), theSource, thePack, y); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.edits(theDir+"index.ts", "i1")
	if _, err := w.Back(ownerCtx(t), theSource, thePack); !errors.Is(err, ErrState) {
		t.Fatalf("what landed counts as never added: %v", err)
	}
	w.noLand = nil
	if v := w.again(stepLand, "again"); v.State != Added || !w.landings[0].Fresh || !slices.Equal(w.landings[0].Replaced, []string{"tool"}) {
		t.Fatalf("%+v %+v", v, w.landings)
	}
}

func TestAPackThatLandedUnnoticedIsTakenAwayWhole(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.offers(1, two("i1", "p1"))
	w.noLand = errors.New("the server stops")
	if _, err := w.add(); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.edits(theDir+"index.ts", "i1")
	w.edits(theDir+"parse.ts", "p1")
	w.noLand = nil
	if err := w.Remove(ownerCtx(t), theSource, thePack, false); err != nil {
		t.Fatal(err)
	}
	w.has(theDir+"index.ts", "")
}

func withServer(n string) map[string]string {
	return map[string]string{composeFile: composed("a:" + n), theDir + "index.ts": "i" + n}
}

func TestAWayBackThatStoppedGoesOnWhereItWas(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(withServer("1"), served)
	w.offers(2, withServer("2"), served)
	w.noLand = errors.New("no")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.edits(theDir+"index.ts", "mine")
	w.noLand, w.noServer = nil, errors.New("no")
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Failed {
		t.Fatalf("%+v", v)
	}
	w.noServer = nil
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Added || v.Installed != 1 {
		t.Fatalf("%+v", v)
	}
	w.has(theDir+"index.ts", "mine")
	w.has(composeFile, composed("a:1"))
}

func TestAnUpdateThatDropsASkillIsNoticedWhenItLanded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(map[string]string{theDir + "index.ts": "i1", "widgets/tool-now/index.tsx": "w1"})
	w.offers(2, map[string]string{theDir + "index.ts": "i1"})
	w.noLand = errors.New("no")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	w.ends()
	w.noLand = nil
	w.drops("widgets/tool-now/index.tsx")
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	if v := w.rests(); v.State != Added || v.Installed != 1 {
		t.Fatalf("%+v", v)
	}
	w.has("widgets/tool-now/index.tsx", "w1")
}

func TestTheWayBackBringsWhatStoodThereAtTheLastYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.added(two("i1", "p1"))
	w.offers(2, two("i2", "p1"))
	w.noLand = errors.New("no")
	if _, err := w.Update(ownerCtx(t), theSource, thePack, yes(w.get())); err != nil {
		t.Fatal(err)
	}
	w.ends()
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	w.rests()
	w.noLand = nil
	w.edits(theDir+"parse.ts", "mine")
	w.updates()
	if _, err := w.Back(ownerCtx(t), theSource, thePack); err != nil {
		t.Fatal(err)
	}
	w.rests()
	w.has(theDir+"parse.ts", "mine")
	w.has(theDir+"index.ts", "i1")
}

func TestTheWayBackNamesAFileInASkillTheUpdateDropped(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	at := "widgets/tool-now/index.tsx"
	w.added(map[string]string{theDir + "index.ts": "i1", at: "w1"})
	w.offers(2, map[string]string{theDir + "index.ts": "i2"})
	w.updates()
	w.edits(at, "mine")
	if v := w.get(); !slices.Equal(v.BackLoses, []string{at}) {
		t.Fatalf("%v", v.BackLoses)
	}
}
