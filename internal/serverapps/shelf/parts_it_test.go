//go:build it

package shelf_test

import (
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// walk is one app whose parts are switched while it is in use.
type walk struct {
	*machine
	pack  shelf.Packed
	words map[string]string
	// wrote are the numbers of the requests of write that were made.
	wrote map[int]bool
}

func (w *walk) test() shelf.Test { return w.pack.Test.With(w.plan(w.pack.App)) }

func (w *walk) uses() map[string]bool {
	w.t.Helper()
	out := map[string]bool{}
	for _, x := range w.detail().Include {
		out[x.ID] = x.Use
	}
	return out
}

// good looks at everything that is on: its settings, what was written before, each program and each page.
func (w *walk) good(when string) {
	w.t.Helper()
	w.settled(w.pack.App)
	w.addSecrets(w.pack, w.words)
	v, test := w.enter(w.words), w.test()
	v.must(when+": sign in", test.SignIn)
	plan := w.plan(w.pack.App)
	for i, q := range w.pack.Test.Write {
		one := shelf.Test{Write: []shelf.Request{q}}.With(plan).Write
		if !w.wrote[i] && len(one) > 0 {
			v.must(when+": write", one)
			w.wrote[i] = true
		}
	}
	v.must(when+": read", test.Read)
	w.words = v.words
	w.whole(when)
	w.shut(v)
	w.t.Log("good " + when)
}

// shut comes to every page as a stranger, who has no session of the panel.
func (w *walk) shut(v *visit) {
	w.t.Helper()
	pages := map[string]string{"": v.at}
	maps.Copy(pages, v.pages)
	panel := "http://" + net.JoinHostPort(w.at.panel, "8080") + serverapps.OpenPath("", "")
	for page, at := range pages {
		stranger := &visit{m: w.machine, c: client(w.t), at: at, words: map[string]string{}}
		if res, _ := stranger.do(http.MethodGet, at+"/", nil, ""); !strings.HasPrefix(res.Header.Get("Location"), panel) {
			w.t.Errorf("the page %q answers a stranger with %d %q", page, res.StatusCode, res.Header.Get("Location"))
		}
		if _, _, err := stranger.browse(stranger.c, at+"/"); err == nil {
			w.t.Errorf("the page %q lets a stranger in", page)
		}
	}
}

func (w *walk) switches(when string, parts map[string]bool) {
	w.t.Helper()
	w.signIn()
	w.applies(w.detail().Files, parts, w.pack.Test.Secrets)
	is := w.uses()
	for id, use := range parts {
		if is[id] != use {
			w.t.Fatalf("%s: %s is on: %v", when, id, is[id])
		}
	}
	w.good(when)
}

// lacking are the parts that nothing they need would be left for.
func lacking(include []serverapps.ServerAppInclude, use map[string]bool) []string {
	out := []string{}
	for _, x := range include {
		if use[x.ID] && len(x.Needs) > 0 && !slices.ContainsFunc(x.Needs, func(id string) bool { return use[id] }) {
			out = append(out, x.ID)
		}
	}
	return out
}

// chosen are the parts that are on at first, with the first of those they need where none is.
func chosen(include []serverapps.ServerAppInclude) map[string]bool {
	use, all := map[string]bool{}, map[string]serverapps.ServerAppInclude{}
	for _, x := range include {
		use[x.ID], all[x.ID] = x.Use, x
	}
	for more := lacking(include, use); len(more) > 0; more = lacking(include, use) {
		use[all[more[0]].Needs[0]] = true
	}
	return use
}

func all(include []serverapps.ServerAppInclude, use bool) map[string]bool {
	out := map[string]bool{}
	for _, x := range include {
		out[x.ID] = use
	}
	return out
}

// uncopied puts a file into each folder that only the parts that are off write to and no copy takes. It must not come back
// with a copy.
func (w *walk) uncopied(whole spec.Plan, off []serverapps.ServerAppInclude) {
	w.t.Helper()
	marks := []string{}
	for _, f := range whole.Copies.Folders {
		if f.Take != "skip" || !slices.ContainsFunc(off, func(x serverapps.ServerAppInclude) bool { return ofPart(whole, x, f.Folder) }) {
			continue
		}
		mark := filepath.Join("/var/lib/popcan-apps/data", *app, f.Folder, "shelf-mark")
		if err := os.WriteFile(mark, []byte("x"), 0o644); err != nil {
			w.t.Fatal(err)
		}
		marks = append(marks, mark)
	}
	if len(marks) == 0 {
		return
	}
	id := w.copy()
	for _, mark := range marks {
		if err := os.Remove(mark); err != nil {
			w.t.Fatal(err)
		}
	}
	w.restore(id)
	for _, mark := range marks {
		if _, err := os.Stat(mark); err == nil {
			w.t.Errorf("%s was in a copy", mark)
		}
	}
	w.good("after a copy without the folders of what is off")
}

func ofPart(p spec.Plan, x serverapps.ServerAppInclude, folder string) bool {
	return slices.ContainsFunc(p.Services, func(s spec.Service) bool {
		return slices.Contains(x.Services, s.Name) && slices.ContainsFunc(s.Mounts, func(m spec.Mount) bool { return m.Kind == spec.FromOwn && m.Name == folder })
	})
}

// TestITShelfParts begins with everything off that may be, switches it on one after another, and off and on again. The number
// of steps grows with that of the parts, not with that of the choices.
func TestITShelfParts(t *testing.T) {
	p, ok := packIn(t, *now)
	if !ok {
		t.Fatalf("no pack has the app %q", *app)
	}
	home, moved := placesOf(p.App)
	w := &walk{machine: &machine{t: t}, pack: p, wrote: map[int]bool{}}
	include := w.begins(home, p.App).Include
	if len(include) == 0 {
		t.Skip("nothing of it can be switched")
	}
	use := all(include, false)
	w.install(p, use)
	var made bool
	w.words, made, _ = w.wordsOf(p)
	if !made && len(p.Test.First) > 0 {
		v := w.enter(w.words)
		v.must("first", w.test().First)
		w.words = v.words
	}
	least := w.copy()
	w.good("with the least")

	for len(include) > 0 {
		i := slices.IndexFunc(include, func(x serverapps.ServerAppInclude) bool {
			next := maps.Clone(use)
			next[x.ID] = true
			return !use[x.ID] && len(lacking(include, next)) == 0
		})
		if i < 0 {
			break
		}
		use[include[i].ID] = true
		w.switches("with "+include[i].ID, map[string]bool{include[i].ID: true})
	}
	if left := slices.DeleteFunc(slices.Collect(maps.Keys(use)), func(id string) bool { return use[id] }); len(left) > 0 {
		t.Fatalf("nothing leads to %v", left)
	}
	whole := w.plan(p.App)

	var j serverapps.ServerJob
	w.call(http.MethodPost, "/server-apps/"+*app+"/restart", nil, &j)
	w.job(j)
	w.good("with everything after a restart")
	w.goes(moved, p.App)
	w.good("with everything at another address")
	full := w.copy()

	for _, x := range include {
		next := all(include, true)
		next[x.ID] = false
		off := []serverapps.ServerAppInclude{x}
		for more := lacking(include, next); len(more) > 0; more = lacking(include, next) {
			for _, id := range more {
				next[id] = false
				off = append(off, include[slices.IndexFunc(include, func(x serverapps.ServerAppInclude) bool { return x.ID == id })])
			}
		}
		w.switches("without "+x.ID, next)
		w.uncopied(whole, off)
		w.switches("with "+x.ID+" again", all(include, true))
	}

	w.restore(least)
	for id, on := range w.uses() {
		if on {
			t.Errorf("the first copy came back with %s", id)
		}
	}
	v := w.enter(w.words)
	v.must("after the first copy: sign in", w.test().SignIn)
	if read := w.test().Read; len(read) > 0 && v.steps(read) == nil {
		t.Error("what was written later is there after the first copy came back")
	}
	w.restore(full)
	if is := w.uses(); !maps.Equal(is, all(include, true)) {
		t.Errorf("the second copy came back with %v", is)
	}
	w.good("after the second copy")

	w.signIn()
	w.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	w.job(j)
	w.gone()
	t.Logf("%d parts", len(include))
}
