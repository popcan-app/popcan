package packs

import (
	"testing"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

const ownFile = "server/tool/files/tool.conf"

func (w *world) ownText(of string) string {
	w.t.Helper()
	get := w.Base
	if of == "merged" {
		get = w.Merged
	}
	f, ok := get(w.t.Context(), thePack)
	if !ok {
		return "none"
	}
	return string(f.Own["tool.conf"])
}

func TestTheOwnFilesOfAServerAppGoWithIt(t *testing.T) {
	t.Parallel()
	files := func(image, conf string) map[string]string {
		return map[string]string{composeFile: composed("a:" + image), ownFile: conf}
	}
	w := newWorld(t)
	w.added(files("1", "one"), served)
	w.has(ownFile, "one")
	if got := w.ownText("base"); got != "one" {
		t.Errorf("the base has %q", got)
	}
	w.offers(2, files("2", "two"), served)
	if got := w.ownText("merged"); got != "two" {
		t.Errorf("the next version has %q", got)
	}
	w.edits(ownFile, "mine")
	if got := w.ownText("merged"); got != "none" {
		t.Errorf("a conflict was given out: %q", got)
	}
	w.offers(2, files("2", "one"), served)
	if got := w.ownText("merged"); got != "mine" {
		t.Errorf("the owner's file became %q", got)
	}
}

func TestAPackWithCodeBesideItsServerAppIsNamed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := memos(t)
	for _, beside := range []bool{false, true} {
		if beside {
			files["widgets/memos-now/index.tsx"] = []byte("export default () => null\n")
		}
		p, problems := packfile.Read("memos", files, true)
		if len(problems) > 0 {
			t.Fatalf("%+v", problems)
		}
		w.packs[theSource+"/memos"] = p
		w.listed = []sources.Listed{{Source: theSource, Header: p.Header, Digest: p.Digest}}
		if all := w.Apps(t.Context()); len(all) != 1 || all[0].Beside != beside {
			t.Errorf("want beside %v: %+v", beside, all)
		}
	}
}

func TestAChangedOwnFileKeepsAnUpdateFromComingAlone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	community := func(version int, files map[string]string) {
		w.offers(version, files, served)
		w.packs[sources.Community+"/"+thePack] = w.packs[theSource+"/"+thePack]
		w.listed[0].Source = sources.Community
	}
	community(1, map[string]string{composeFile: composed("a:1"), ownFile: "one"})
	v, err := w.Get(ownerCtx(t), sources.Community, thePack, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add(ownerCtx(t), sources.Community, thePack, yes(v)); err != nil {
		t.Fatal(err)
	}
	w.ends()
	community(2, map[string]string{composeFile: composed("a:2"), ownFile: "two"})
	if !w.Alone(t.Context(), thePack) {
		t.Error("the owner changed nothing")
	}
	w.edits(ownFile, "mine")
	if w.Alone(t.Context(), thePack) {
		t.Error("a changed file would be written over at night")
	}
}
