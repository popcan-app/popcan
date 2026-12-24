package views_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const keptModule = `import { defineWidget, definePage, useState, Face, Button, Row, Text } from "popcan/widgets"
export const meta = { name: "Cups" }
export default defineWidget({
  title: "Cups",
  sizes: ["s", "m"],
  render({ size }) {
    const [n, setN] = useState("n", 1)
    const [open, setOpen] = useState("open", false)
    const [tab, setTab] = useState<"day" | "week">("tab", "day")
    if (n === 4) throw new Error("four cups")
    return (
      <Face big={String(n)} title={tab} detail={open ? "open" : "shut"}>
        <Button label="More" action={setN.step(1, { max: 5 })} />
        <Button label="Turn" action={setOpen.toggle()} />
        {size === "m" && <Row title="Week" action={setTab("week")} />}
      </Face>
    )
  },
})
export const list = definePage({
  name: "list",
  title: "List",
  params: { id: "text" },
  render({ params }) {
    const [n, setN] = useState("n", 0)
    return (
      <>
        <Text>{(params.id ?? "all") + " has " + n}</Text>
        <Button label="More" action={setN.step(1, { max: 30 })} />
      </>
    )
  },
})
`

type keptEnv struct {
	*env
	*testing.T
	n int
}

func newKeptEnv(t *testing.T, now func() time.Time) *keptEnv {
	t.Helper()
	e := &keptEnv{env: newEnvAt(t, now), T: t}
	e.widgets.SetRedraw(e.views.Touch)
	e.widgets.SetDrawable(e.views.Drawable)
	e.put(keptModule)
	return e
}

func (e *keptEnv) put(src string) {
	e.Helper()
	e.save(e.T, "cups", scripthost.Files{"index.tsx": src})
	e.approve(e.T, "cups")
	e.flush(e.T)
}

func (e *keptEnv) shown(size string) home.HomeWidget {
	e.Helper()
	list, err := e.widgets.List(e.Context(), "skill:cups")
	if err != nil || len(list) != 1 {
		e.Fatal(list, err)
	}
	if _, err := e.widgets.SetLayout(e.Context(), list[0].ID, widgets.Layout{Size: size, Tone: "plain"}); err != nil {
		e.Fatal(err)
	}
	ws, err := e.widgets.Home().Widgets(e.Context())
	if err != nil || len(ws) != 1 {
		e.Fatal(ws, err)
	}
	w, ok := home.Shown(widgets.HomeSource, ws[0])
	if !ok {
		e.Fatal("not shown")
	}
	return w
}

func (e *keptEnv) press(size, place, want string) {
	e.Helper()
	w := e.shown(size)
	e.n++
	list, _ := e.widgets.List(e.Context(), "skill:cups")
	a, err := e.widgets.Tap(e.Context(), list[0].ID, widgets.TapRequest{Action: w.Taps[place], Version: w.UpdatedAt, Size: size, Key: fmt.Sprintf("press-%010d", e.n)})
	if err != nil || a.Outcome != want || a.Run != "" {
		e.Fatalf("%s: %+v %v", place, a, err)
	}
}

func (e *keptEnv) says(size string) string {
	e.Helper()
	f := e.shown(size).Definition.Face
	return f.Big + " " + f.Title + " " + f.Detail
}

func fixed() time.Time { return time.Unix(1_800_000_000, 0) }

func TestATapOnStateDrawsTheWidgetAgain(t *testing.T) {
	e := newKeptEnv(t, fixed)
	if got := e.says("s"); got != "1 day shut" {
		t.Fatal(got)
	}
	calls := e.host.calls
	e.press("s", "face.buttons.0", "done")
	e.press("s", "face.buttons.0", "done")
	e.press("m", "face.rows.0", "done")
	e.press("m", "face.buttons.1", "done")
	if e.host.calls != calls {
		t.Fatal("a tap woke the runner by itself")
	}
	e.flush(t)
	if e.host.calls != calls+1 {
		t.Fatalf("four taps took %d calls; only the widget is drawn, once", e.host.calls-calls)
	}
	for _, size := range []string{"s", "m"} {
		if got := e.says(size); got != "3 week open" {
			t.Fatal(size, got)
		}
	}
	e.press("s", "face.buttons.0", "done")
	e.flush(t)
	if got := e.says("s"); got != "1 day shut" {
		t.Fatal("values no render can take stayed", got)
	}
	e.press("m", "face.rows.0", "done")
	e.press("s", "face.buttons.1", "done")
	e.flush(t)
	if got := e.says("s"); got != "1 week open" {
		t.Fatal(got)
	}
	calls = e.host.calls
	e.views.TouchAll()
	e.flush(t)
	if e.host.calls != calls {
		t.Fatal("drawn again with the same values")
	}
	e.put(strings.Replace(strings.Replace(keptModule, `useState("n", 1)`, `useState("n", "few")`, 1), `setN.step(1, { max: 5 })`, `setN("many")`, 1))
	if got := e.says("s"); got != "few week open" {
		t.Fatal(got)
	}
	e.put(keptModule)
	if got := e.says("s"); got != "1 week open" {
		t.Fatal("a value of an older type came back", got)
	}
}

func (e *keptEnv) pageText(query string) string {
	e.Helper()
	r, err := e.views.PageRow(e.Context(), "cups", "list", query)
	if err != nil {
		e.Fatal(err)
	}
	p, err := pagedef.Parse(r.Tree)
	if err != nil {
		e.Fatal(err)
	}
	return p.Blocks[0].Text
}

func nothing(*db.Queries) error { return nil }

func TestAPageKeepsValuesForEachSetOfParams(t *testing.T) {
	now := fixed()
	e := newKeptEnv(t, func() time.Time { return now })
	if !e.views.WantPage(t.Context(), "cups", "list", "id=a") {
		t.Fatal("not wanted")
	}
	e.flush(t)
	more, err := widgetdef.ParseState("state:n?step=1&max=30")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if ok, err := e.views.ChangePage(t.Context(), "cups", "list", "id=a", more, nothing); err != nil || !ok {
				t.Error(ok, err)
			}
		})
	}
	wg.Wait()
	calls := e.host.calls
	e.flush(t)
	if a, all := e.pageText("id=a"), e.pageText(""); a != "a has 20" || all != "all has 0" || e.host.calls != calls+1 {
		t.Fatal(a, all, e.host.calls-calls)
	}
	broken := errors.New("broken")
	if _, err := e.views.ChangePage(t.Context(), "cups", "list", "id=a", more, func(*db.Queries) error { return broken }); !errors.Is(err, broken) {
		t.Fatal(err)
	}
	e.views.TouchAll()
	e.flush(t)
	if a := e.pageText("id=a"); a != "a has 20" {
		t.Fatal("a press that was not recorded counted", a)
	}
	gone := widgetdef.StateTap{Key: "gone", Op: widgetdef.StateToggle}
	for _, c := range []struct {
		page, query string
		tap         widgetdef.StateTap
		want        error
	}{{"page_none", "", more, widgets.ErrNoFunction}, {"list", "id=b", more, views.ErrNotFound}, {"list", "id=a", gone, views.ErrNotFound}} {
		if _, err := e.views.ChangePage(t.Context(), "cups", c.page, c.query, c.tap, nothing); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	now = now.Add(views.VariantIdle + time.Hour)
	e.views.TouchAll()
	e.flush(t)
	if !e.views.WantPage(t.Context(), "cups", "list", "id=a") {
		t.Fatal("not wanted")
	}
	e.flush(t)
	if a := e.pageText("id=a"); a != "a has 0" {
		t.Fatal("values outlived their params", a)
	}
}

func (e *keptEnv) more(query string) error {
	more, err := widgetdef.ParseState("state:n?step=1&max=30")
	if err != nil {
		e.Fatal(err)
	}
	_, err = e.views.ChangePage(e.Context(), "cups", "list", query, more, nothing)
	return err
}

func TestNothingIsKeptWhileTheNewCodeWaits(t *testing.T) {
	e := newKeptEnv(t, fixed)
	next := strings.ReplaceAll(strings.Replace(keptModule, `title={tab}`, `title={"new " + tab}`, 1), " has ", " holds ")
	e.save(t, "cups", scripthost.Files{"index.tsx": next})
	e.flush(t)
	e.press("s", "face.buttons.0", "refused")
	if err := e.more(""); !errors.Is(err, widgets.ErrNotApproved) {
		t.Fatal(err)
	}
	e.approve(t, "cups")
	e.flush(t)
	if got, page := e.says("s"), e.pageText(""); got != "1 new day shut" || page != "all holds 0" {
		t.Fatal(got, page)
	}
	e.press("s", "face.buttons.0", "done")
	if err := e.more(""); err != nil {
		t.Fatal(err)
	}
	for slug, id := range map[string]string{"cups": "other", "none": "cups"} {
		if err := e.views.Drawable(t.Context(), slug, id); !errors.Is(err, widgets.ErrNoFunction) {
			t.Errorf("%s of %s: %v", id, slug, err)
		}
	}
}

func TestValuesThatBreakADrawingAreForgotten(t *testing.T) {
	e := newKeptEnv(t, fixed)
	for range 5 {
		if err := e.more(""); err != nil {
			t.Fatal(err)
		}
	}
	e.press("m", "face.rows.0", "done")
	e.flush(t)
	if got, page := e.says("s"), e.pageText(""); got != "1 week shut" || page != "all has 5" {
		t.Fatal(got, page)
	}
	next := strings.Replace(keptModule, "if (n === 4)", `if (tab === "week")`, 1)
	next = strings.Replace(next, `return (
      <>`, `if (n === 5) throw new Error("five")
    return (
      <>`, 1)
	e.put(next)
	list, err := e.widgets.List(t.Context(), "skill:cups")
	if err != nil || list[0].ViewError != "" {
		t.Fatal(list, err)
	}
	if got, page := e.says("s"), e.pageText(""); got != "1 day shut" || page != "all has 0" {
		t.Fatal(got, page)
	}
	calls := e.host.calls
	e.views.TouchAll()
	e.flush(t)
	if e.host.calls != calls {
		t.Fatal("drawn again with nothing new")
	}
	e.press("s", "face.buttons.0", "done")
	e.flush(t)
	if got := e.says("s"); got != "2 day shut" {
		t.Fatal(got)
	}
	e.put(strings.Replace(keptModule, "if (n === 4)", "if (n > 0)", 1))
	e.put(keptModule)
	if got := e.says("s"); got != "2 day shut" {
		t.Fatal("code that never draws took the values along", got)
	}
}
