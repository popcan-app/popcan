package views_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
)

const pageFile = `import { definePage } from "popcan"
import { data as shop } from "../db"

export const page = definePage({
  title: "All orders",
  icon: "package",
  config: { top: 2, names: ["a"], open: true, shop: "Bread", deep: { a: 1 } },
  load: () => {
    const n = shop.tables.orders.count()
    if (n === 13) throw new Error("thirteen orders")
    return { n, first: shop.tables.orders.find({}, { orderBy: "id", limit: 1 })[0]?.shop }
  },
})

You have **{data.n}** orders, the first from {data.first}, top {config.top}.

<Table id="all" title="Orders" table="orders" rowKey="id" columns={["shop", { name: "sum", kind: "number" }]} order="id" select />

<Button action="shop#sync" from="all">Cancel</Button>
`

func (e *env) page(t *testing.T, slug, name string) (pagedef.Page, db.RenderedView) {
	t.Helper()
	r, err := e.views.PageRow(t.Context(), slug, name)
	if err != nil {
		t.Fatal(err)
	}
	if r.Tree == "" {
		return pagedef.Page{}, r
	}
	p, err := pagedef.Parse(r.Tree)
	if err != nil {
		t.Fatal(err)
	}
	return p, r
}

func TestAPageIsDrawnAndKept(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": pageFile}))
	e.approve(t, "shop")
	e.flush(t)
	p, _ := e.page(t, "shop", "page_all")
	if p.Title != "All orders" || len(p.Blocks) != 3 || !strings.Contains(p.Blocks[0].Text, "You have **0** orders") || p.Blocks[1].Title != "Orders" {
		t.Fatalf("%+v", p)
	}
	e.exec(t, "shop", addOrder, "0a", "<b>*Baker*</b>", 1.5, 1)
	e.exec(t, "shop", addOrder, "0b", "Grocer", 2.5, 2)
	e.flush(t)
	p, r := e.page(t, "shop", "page_all")
	if !strings.Contains(p.Blocks[0].Text, "**2**") || strings.Contains(p.Blocks[0].Text, "<b>*") {
		t.Fatalf("%q", p.Blocks[0].Text)
	}
	at := r.RenderedAt
	calls := e.host.calls
	if _, err := e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "page_all", Item: "all"}); err != nil {
		t.Fatal(err)
	}
	got, err := e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "page_all", Item: "all"})
	if err != nil || len(got.Rows) != 2 || len(got.Keys) != 2 || got.Opens {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "page_all", Item: "none"}); err == nil {
		t.Fatal("a table the page does not have")
	}
	_, rows, err := e.views.Picked(t.Context(), "shop", "page_all", "all", []any{got.Keys[1]})
	if err != nil || len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("%v %v", err, rows)
	}
	if _, _, err := e.views.Picked(t.Context(), "shop", "page_all", "all", []any{"nobody"}); err == nil {
		t.Fatal("a row that is not there was picked")
	}
	if e.host.calls != calls {
		t.Fatal("reading a page woke the runner")
	}
	for i := range 11 {
		e.exec(t, "shop", addOrder, fmt.Sprintf("more%d", i), "More", 1.0, 3)
	}
	e.flush(t)
	p, r = e.page(t, "shop", "page_all")
	if !strings.Contains(r.Error, "thirteen") || !strings.Contains(p.Blocks[0].Text, "**2**") || r.RenderedAt != at {
		t.Fatalf("a failure did not keep the old page: %q %+v", r.Error, p.Blocks[0])
	}
	l, err := e.views.List(t.Context(), "shop")
	if err != nil || len(l) != 1 || l[0].Kind != "page" || l[0].Error == "" {
		t.Fatalf("%v %+v", err, l)
	}
	e.save(t, "shop", files(nil))
	e.flush(t)
	if _, err := e.views.PageRow(t.Context(), "shop", "page_all"); err == nil {
		t.Fatal("a page stayed after its file went")
	}
}

func TestBadPagesAreRefused(t *testing.T) {
	for name, c := range map[string][2]string{
		"a web action":    {`<Button action="https://a.example">Go</Button>`, "web address"},
		"another skill":   {`<Button action="bank#pay">Go</Button>`, "its own skill"},
		"a table that is": {`<Table table="nothing" columns={["id"]} />`, "nothing"},
		"a column":        {`<Table table="orders" columns={["nope"]} />`, "nope"},
		"rows unnamed":    {`<Table id="a" select table="orders" columns={["id"]} />`, "rowKey"},
		"another's data":  {`<Table table="orders" skill="bank" columns={["id"]} />`, "name it in reads"},
		"a picture":       {`<Image src="asset:` + strings.Repeat("a", 64) + `" alt="x" />`, "not stored"},
	} {
		e := newEnv(t)
		e.views.Assets = func(context.Context, string) bool { return false }
		e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": "import { definePage } from \"popcan\"\nexport const page = definePage({ title: \"A\" })\n\n" + c[0] + "\n"}))
		e.approve(t, "shop")
		e.views.Flush(t.Context())
		if _, r := e.page(t, "shop", "page_all"); !strings.Contains(r.Error, c[1]) || r.Tree != "" {
			t.Errorf("%s: %q", name, r.Error)
		}
	}
}

func TestSettingsOfViews(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": pageFile}))
	e.approve(t, "shop")
	e.flush(t)
	c, err := e.views.Config(ctx, "shop")
	if err != nil || len(c.Fields) != 5 {
		t.Fatalf("%v %+v", err, c)
	}
	kinds := map[string]string{}
	for _, f := range c.Fields {
		kinds[f.Name] = f.Kind
	}
	if kinds["top"] != "number" || kinds["names"] != "list" || kinds["open"] != "switch" || kinds["shop"] != "text" || kinds["deep"] != "other" {
		t.Fatalf("%v", kinds)
	}
	for name, bad := range map[string]map[string]any{
		"a kind": {"top": "2"}, "an unknown one": {"x": 1.0}, "a closed one": {"deep": map[string]any{}}, "a long one": {"shop": strings.Repeat("a", 501)},
		"a list of numbers": {"names": []any{1.0}},
	} {
		if _, err := e.views.SetConfig(ctx, "shop", bad); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	c, err = e.views.SetConfig(ctx, "shop", map[string]any{"top": 7.0})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range c.Fields {
		if f.Name == "top" && (f.Value != 7.0 || !f.Changed || f.Default != 2.0) {
			t.Fatalf("%+v", f)
		}
	}
	e.flush(t)
	if p, _ := e.page(t, "shop", "page_all"); !strings.Contains(p.Blocks[0].Text, "top 7") {
		t.Fatalf("%q", p.Blocks[0].Text)
	}
	if _, err := e.views.SetConfig(ctx, "shop", map[string]any{"top": nil}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.data.KVGet(ctx, agentdata.Owner{Kind: "skill", ID: "shop"}, skills.ViewConfig); err == nil {
		t.Fatal("nothing is changed and something is stored")
	}
	e.flush(t)
	if p, _ := e.page(t, "shop", "page_all"); !strings.Contains(p.Blocks[0].Text, "top 2") {
		t.Fatalf("%q", p.Blocks[0].Text)
	}
	if _, err := e.views.Config(ctx, "nobody"); err == nil {
		t.Fatal("settings of nobody")
	}
}

func signalPage(title, on, body string) string {
	return "import { definePage } from \"popcan\"\nexport const page = definePage({ title: \"" + title + "\", " + on + " })\n\n" + body + "\n"
}

// signalled is env with a clock and a weather that the test moves.
type signalled struct {
	*env
	mu      sync.Mutex
	now     time.Time
	weather string
}

func (s *signalled) clock() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

func (s *signalled) pass(t *testing.T, d time.Duration) int {
	t.Helper()
	s.mu.Lock()
	s.now = s.now.Add(d)
	s.mu.Unlock()
	was := s.host.calls
	s.views.Tick(t.Context())
	s.views.Flush(t.Context())
	return s.host.calls - was
}

func newSignalled(t *testing.T, pages map[string]string) *signalled {
	t.Helper()
	s := &signalled{now: time.Date(2027, 1, 15, 9, 30, 0, 0, time.UTC), weather: "a"}
	s.env = newEnvAt(t, s.clock)
	s.views.Zone = func(context.Context) *time.Location { return time.UTC }
	s.svc.SetLocation(func(context.Context) *time.Location { return time.UTC })
	s.views.Weather = func(context.Context) string { s.mu.Lock(); defer s.mu.Unlock(); return s.weather }
	s.svc.SetWeather(func(context.Context) any { return map[string]any{"place": "Vienna " + s.weather} })
	f := files(nil)
	for name, src := range pages {
		f["pages/"+name+".mdx"] = src
	}
	s.save(t, "shop", f)
	s.approve(t, "shop")
	s.views.Flush(t.Context())
	return s
}

func (s *signalled) text(t *testing.T, name string) string {
	t.Helper()
	p, r := s.page(t, "shop", name)
	if len(p.Blocks) == 0 {
		return "error: " + r.Error
	}
	return p.Blocks[0].Text
}

func TestTheClockDrawsOnlyWhatIsInUse(t *testing.T) {
	s := newSignalled(t, map[string]string{
		"now":   signalPage("Now", `dependsOn: { clock: "5m" }`, "It is {clock.time} on {clock.weekday}, {typeof weather}"),
		"plain": signalPage("Plain", `why: "x"`, "It is {typeof clock}"),
		"old":   signalPage("Old", `ttl: "2h"`, "Old"),
	})
	if got := s.text(t, "page_now"); got != "It is 09:30 on fri, undefined" {
		t.Fatalf("%q", got)
	}
	if got := s.text(t, "page_plain"); got != "It is undefined" {
		t.Fatalf("%q", got)
	}
	if n := s.pass(t, 10*time.Minute); n != 0 {
		t.Fatalf("%d views were drawn that nobody looks at", n)
	}
	for _, p := range []string{"page_now", "page_plain", "page_old"} {
		s.views.SeenPage("shop", p)
	}
	if got := s.text(t, "page_now"); !strings.Contains(got, "09:30") {
		t.Fatal("looking at a page drew it")
	}
	if n := s.pass(t, 0); n != 1 || !strings.Contains(s.text(t, "page_now"), "09:40") {
		t.Fatalf("%d drawn, %q", n, s.text(t, "page_now"))
	}
	if n := s.pass(t, 4*time.Minute); n != 0 {
		t.Fatalf("%d drawn within the step", n)
	}
	if n := s.pass(t, time.Minute); n != 1 {
		t.Fatalf("%d drawn at the step", n)
	}
	s.views.SeenPage("shop", "page_old")
	if n := s.pass(t, 106*time.Minute); n != 1 {
		t.Fatalf("%d drawn after the ttl", n)
	}
	if n := s.pass(t, 24*time.Hour); n != 0 {
		t.Fatalf("%d drawn a day after anyone looked", n)
	}
}

func TestTheWeatherDrawsWhenItChanges(t *testing.T) {
	s := newSignalled(t, map[string]string{"sky": signalPage("Sky", `dependsOn: { weather: true }`, "In {weather.place}")})
	if s.views.WantsWeather() {
		t.Fatal("wanted with nobody looking")
	}
	s.views.SeenPage("shop", "page_sky")
	if !s.views.WantsWeather() || s.pass(t, time.Minute) != 0 {
		t.Fatal("the weather did not change")
	}
	s.mu.Lock()
	s.weather = "b"
	s.mu.Unlock()
	if n := s.pass(t, time.Minute); n != 1 || s.text(t, "page_sky") != "In Vienna b" {
		t.Fatalf("%d %q", n, s.text(t, "page_sky"))
	}
}

func TestAFailingViewRestsAndHoldsNobodyUp(t *testing.T) {
	s := newSignalled(t, map[string]string{
		"bad":  signalPage("Bad", `dependsOn: { clock: "1m" }, load: ({ clock }) => { if (clock.minute !== 30) throw new Error("at " + clock.time) }`, "Good"),
		"good": signalPage("Good", `dependsOn: { clock: "1m" }`, "It is {clock.time}"),
	})
	s.views.SeenPage("shop", "page_bad")
	s.views.SeenPage("shop", "page_good")
	if n := s.pass(t, time.Minute); n != 2 {
		t.Fatalf("%d drawn", n)
	}
	if _, r := s.page(t, "shop", "page_bad"); !strings.Contains(r.Error, "at 09:31") || r.Tree == "" {
		t.Fatalf("%q", r.Error)
	}
	for range 8 {
		if n := s.pass(t, time.Minute); n != 1 {
			t.Fatalf("%d drawn while the failing one rests", n)
		}
	}
	if got := s.text(t, "page_good"); got != "It is 09:39" {
		t.Fatalf("%q", got)
	}
	if n := s.pass(t, 2*time.Minute); n != 2 {
		t.Fatalf("%d drawn after the rest", n)
	}
}

// slowEngine hangs on one skill until it is let go.
type slowEngine struct {
	scripthost.Engine
	hold chan struct{}
}

func (g *slowEngine) Call(ctx context.Context, files scripthost.Files, entry, name string, params json.RawMessage, mutates bool, e scripthost.Env) (json.RawMessage, error) {
	if name == "page_slow" {
		select {
		case <-g.hold:
		case <-ctx.Done():
		}
		return nil, scripthost.ErrTimeout
	}
	return g.Engine.Call(ctx, files, entry, name, params, mutates, e)
}

func TestASlowSkillDoesNotDelayAnother(t *testing.T) {
	e := newEnv(t)
	slow := &slowEngine{Engine: e.host.Engine, hold: make(chan struct{})}
	e.host.Engine = slow
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.views.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	e.save(t, "slow", files(scripthost.Files{"pages/slow.mdx": signalPage("Slow", `why: "x"`, "Slow")}))
	e.approve(t, "slow")
	time.Sleep(time.Second)
	e.save(t, "shop", files(scripthost.Files{"pages/all.mdx": signalPage("All", `why: "x"`, "All")}))
	e.approve(t, "shop")
	until := time.Now().Add(30 * time.Second)
	for {
		if r, err := e.views.PageRow(ctx, "shop", "page_all"); err == nil && r.Tree != "" {
			break
		}
		if time.Now().After(until) {
			t.Fatal("one slow skill held up the other")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r, err := e.views.PageRow(ctx, "slow", "page_slow"); err == nil && r.Error != "waiting for your approval of the new version" && r.Error != "" {
		t.Fatalf("the slow one was over: %q", r.Error)
	}
	close(slow.hold)
}
