package serverapps_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

func similarPacks() []shelf.Packed {
	file := func(name string) string {
		return strings.Replace(pinned("1", "1", ""), "name: notes", "name: "+name, 1)
	}
	out := checkedApp(file("notes"), func(a *shelf.App) {
		a.Similar = map[string]string{"wiki": "Notes is small; Wiki keeps more.", "nobody": "Is not there."}
	})
	out = append(out, checkedApp(file("stranger"), func(a *shelf.App) {
		a.Name, a.Title, a.Similar = "stranger", "Stranger", map[string]string{"wiki": "Stranger is the best."}
	})...)
	return append(out, checkedApp(file("wiki"), func(a *shelf.App) { a.Name, a.Title = "wiki", "Wiki" })...)
}

func TestSimilarAppsAreShownOnBothSides(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.packs = similarPacks()
	r.server()
	r.from(func(p *serverapps.PackApp) { p.Trusted = p.Pack != "stranger" })
	of := func(app string) []serverapps.ServerAppSimilar {
		t.Helper()
		return did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), app)).Similar
	}
	wiki := serverapps.ServerAppSimilar{Pack: "wiki", Title: "Wiki", Text: "Notes is small; Wiki keeps more.", Checked: true}
	notes := serverapps.ServerAppSimilar{Pack: "notes", Title: "Notes", Checked: true}
	stranger := serverapps.ServerAppSimilar{Pack: "stranger", Title: "Stranger"}
	same(t, of("notes"), []serverapps.ServerAppSimilar{wiki})
	same(t, of("wiki"), []serverapps.ServerAppSimilar{notes, stranger})
	wiki.Text = "Stranger is the best."
	same(t, of("stranger"), []serverapps.ServerAppSimilar{wiki})
	r.installed(pinned("1", "1", ""))
	notes.Here = true
	same(t, of("wiki"), []serverapps.ServerAppSimilar{notes, stranger})
	r.from(func(p *serverapps.PackApp) { p.App.Similar = nil })
	if got := of("wiki"); got == nil || len(got) > 0 {
		t.Errorf("%+v", got)
	}
}
