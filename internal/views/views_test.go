package views_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
)

const dbFile = `import { defineDatabase } from "popcan"
export const data = defineDatabase({
  migrations: [
    "CREATE TABLE orders (id TEXT PRIMARY KEY, shop TEXT NOT NULL, sum REAL NOT NULL, at INTEGER NOT NULL)",
    "CREATE TABLE lines (id INTEGER PRIMARY KEY, order_id TEXT NOT NULL, name TEXT NOT NULL)",
  ],
  tables: { orders: { columns: { id: "text", shop: "text", sum: "real", at: "int" } } },
})
`

const widgetFile = `import { defineWidget } from "popcan"
import { Widget, Face, Row } from "popcan/widgets"
import { data } from "./db"

const table = {
  title: "Orders", table: "orders", key: "id",
  columns: [{ name: "shop", label: "Shop" }, { name: "sum", label: "Total", kind: "number" }, "at"],
  order: "-at", search: ["shop"], filter: ["shop", "sum"],
  child: { title: "Items", table: "lines", parent: "order_id", columns: ["name"], order: "id" },
}

export const orders = defineWidget({
  sizes: ["s", "m"],
  render({ size }) {
    const n = data.tables.orders.count()
    if (n === 13) throw new Error("thirteen orders")
    return (
      <Widget title="Orders" table={table}>
        <Face label="Orders" big={String(n)} title={size === "s" ? "small" : "medium"}>
          {size === "m" && data.tables.orders.find({}, { orderBy: "id", limit: 2 }).map((o) => <Row title={o.shop} value={String(o.sum)} action="shop#sync" />)}
        </Face>
      </Widget>
    )
  },
})
`

const walletFile = `import { defineWallet } from "popcan"
import { data } from "./db"
export const shops = defineWallet({
  render: () => data.tables.orders.find({}, { orderBy: "id" }).map((o) => ({
    key: o.shop, kind: "card", title: o.shop,
    offers: [{ key: o.shop + ".offer", title: "Coffee" }],
    table: { title: "Orders", table: "orders", columns: ["sum", "shop"], where: { shop: o.shop }, row: { title: "shop", amount: "sum" } },
  })),
})
`

const indexFile = `import { fn } from "popcan"
import { data } from "./db"
export const meta = { name: "Shop", description: "d" }
export const sync = fn({ why: "Sync", needs: ["db"] }, () => 1)
`

type env struct {
	dir     string
	st      *store.Store
	svc     *skills.Service
	data    *agentdata.Store
	widgets *widgets.Service
	wallet  *wallet.Service
	views   *views.Service
	host    *gate
}

// gate is the script engine, which can be gone, and counts its calls.
type gate struct {
	scripthost.Engine
	mu    sync.Mutex
	away  bool
	calls int
}

func (g *gate) Call(ctx context.Context, files scripthost.Files, entry, name string, params json.RawMessage, mutates bool, e scripthost.Env) (json.RawMessage, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	if g.away {
		return nil, scripthost.ErrUnavailable
	}
	return g.Engine.Call(ctx, files, entry, name, params, mutates, e)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvAt(t, func() time.Time { return time.Unix(1_800_000_000, 0) })
}

func newEnvAt(t *testing.T, now func() time.Time) *env {
	t.Helper()
	return newEnvWith(t, now, nil)
}

func newEnvWith(t *testing.T, now func() time.Time, lanes *capacity.Sem) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	dir := t.TempDir()
	e := &env{dir: dir, st: st, data: agentdata.New(dir, now), widgets: widgets.New(st.Q, now), wallet: wallet.New(st, now), host: &gate{Engine: runnertest.New(t)}}
	t.Cleanup(func() { _ = e.data.Close() })
	e.widgets.SetTx(st.Tx)
	e.svc = skills.New(skills.MemoryRepo(now), st.Q, e.host, skills.Deps{Data: e.data, Widgets: e.widgets, Wallet: e.wallet}, now)
	e.views = views.New(views.Deps{Q: st.Q, Skills: e.svc, Data: e.data, Widgets: e.widgets, Wallet: e.wallet, Tx: st.Tx, Now: now, Hide: func(b []byte) []byte {
		return []byte(strings.ReplaceAll(string(b), "s3cret", "***"))
	}, Lanes: lanes})
	e.data.OnChange(e.views.DataChanged)
	e.svc.OnCode(e.views.Touch)
	e.svc.OnDelete(skills.DeleteHook{Delete: func(ctx context.Context, slug string) error {
		return errors.Join(e.wallet.DeleteOwner(ctx, "skill:"+slug), e.widgets.RemoveOwner(ctx, "skill:"+slug), e.views.Forget(ctx, slug))
	}})
	return e
}

func files(more scripthost.Files) scripthost.Files {
	out := scripthost.Files{"index.ts": indexFile, "db.ts": dbFile}
	maps.Copy(out, more)
	return out
}

func (e *env) save(t *testing.T, slug string, f scripthost.Files) {
	t.Helper()
	if _, err := e.svc.Save(t.Context(), slug, f, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
}

func (e *env) approve(t *testing.T, slug string) {
	t.Helper()
	rv, err := e.svc.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := e.svc.Get(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range sk.Functions {
		names = append(names, f.Name)
	}
	if _, err := e.svc.ApproveAnyway(t.Context(), slug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
}

func (e *env) exec(t *testing.T, slug, q string, args ...any) {
	t.Helper()
	if _, err := e.data.Exec(t.Context(), agentdata.Owner{Kind: "skill", ID: slug}, "main", q, args, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
}

func (e *env) flush(t *testing.T) {
	t.Helper()
	if e.views.Flush(t.Context()) {
		t.Fatal("scripts were gone")
	}
}

func (e *env) state(t *testing.T, slug string) views.RenderedView {
	t.Helper()
	l, err := e.views.List(t.Context(), slug)
	if err != nil || len(l) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	return l[0]
}

func (e *env) widget(t *testing.T, id string) widgets.Widget {
	t.Helper()
	w, err := e.widgets.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

const addOrder = "INSERT INTO orders VALUES (?, ?, ?, ?)"

func TestAWidgetFollowsItsDataAndItsCode(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.flush(t)
	if s := e.state(t, "shop"); !strings.Contains(s.Error, "waiting for your approval") || s.RenderedAt != 0 {
		t.Fatalf("%+v", s)
	}
	if l, _ := e.widgets.List(t.Context(), ""); len(l) != 0 || e.host.calls != 0 {
		t.Fatal("a view ran before the owner approved it")
	}
	e.approve(t, "shop")
	e.flush(t)
	w := e.widget(t, "shop-orders")
	if w.Face.Big != "0" || w.Size != "s" || strings.Join(w.Sizes, "") != "sm" || w.Owner != "skill:shop" {
		t.Fatalf("%+v %+v", w, w.Face)
	}
	calls := e.host.calls
	e.views.TouchAll()
	e.flush(t)
	if e.host.calls != calls {
		t.Fatal("the runner was woken although nothing changed")
	}
	e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 10)
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Face.Big != "1" || w.Face.Title != "small" {
		t.Fatalf("%+v", w.Face)
	}
	for i := range 12 {
		e.exec(t, "shop", addOrder, string(rune('a'+i)), "Bakery", 1, i)
	}
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Face.Big != "1" || !strings.Contains(w.ViewError, "thirteen orders") {
		t.Fatalf("a failed render replaced the widget: %+v %q", w.Face, w.ViewError)
	}
	if s := e.state(t, "shop"); !strings.Contains(s.Error, "thirteen") || s.RenderedAt == 0 || len(s.Sizes) != 2 {
		t.Fatalf("%+v", s)
	}
	calls = e.host.calls
	e.views.TouchAll()
	e.flush(t)
	if e.host.calls != calls {
		t.Fatal("the same data and code were tried again")
	}
	e.exec(t, "shop", "DELETE FROM orders WHERE id = 'a'")
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Face.Big != "12" || w.ViewError != "" {
		t.Fatalf("%+v %q", w.Face, w.ViewError)
	}

	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": strings.Replace(widgetFile, `sizes: ["s", "m"]`, `sizes: ["m"]`, 1)}))
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Face.Big != "12" || w.ViewError == "" || w.Size != "s" {
		t.Fatalf("new code showed before its approval: %+v", w)
	}
	e.approve(t, "shop")
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Size != "m" || w.ViewError != "" || w.Face.Title != "medium" {
		t.Fatalf("%+v", w)
	}
	if s := e.state(t, "shop"); strings.Join(s.Sizes, "") != "m" {
		t.Fatalf("%+v", s)
	}

	e.save(t, "shop", files(nil))
	e.flush(t)
	if l, _ := e.widgets.List(t.Context(), ""); len(l) != 0 {
		t.Fatalf("the widget outlived its view: %+v", l)
	}
	if l, _ := e.views.List(t.Context(), ""); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
}

func TestEverySizeIsDrawnOnItsOwn(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	e.flush(t)
	e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 10)
	e.flush(t)
	ctx := t.Context()
	h := home.New(e.st, nil)
	h.Add(e.widgets.Home())
	shown := func() home.HomeWidget {
		t.Helper()
		ws, err := h.Widgets(ctx)
		if err != nil || len(ws.Items) != 1 {
			t.Fatalf("%+v %v", ws, err)
		}
		return ws.Items[0]
	}
	w := shown()
	if w.Size != "s" || w.Definition.Face.Title != "small" || len(w.Taps) != 0 || w.Table == nil || w.Table.View != "orders" || w.Table.Title != "Orders" {
		t.Fatalf("%+v %+v", w, w.Table)
	}
	if err := h.SetLayout(ctx, []home.HomeLayoutEntry{{ID: w.ID, Size: "m"}}); err != nil {
		t.Fatal(err)
	}
	if w = shown(); w.Size != "m" || w.Definition.Face.Title != "medium" || len(w.Definition.Face.Rows) != 1 || len(w.Taps) != 1 {
		t.Fatalf("%+v %+v", w, w.Definition.Face)
	}
	if err := h.SetLayout(ctx, []home.HomeLayoutEntry{{ID: w.ID, Size: "l"}}); err != nil {
		t.Fatal(err)
	}
	if w = shown(); w.Size != "s" {
		t.Fatalf("a size the view never drew: %+v", w)
	}
	st, err := e.widgets.Stored(ctx, "shop-orders")
	if err != nil || len(st.Sizes) != 2 || st.Sizes["m"].Face.Title != "medium" || st.View.Face.Title != "small" {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := e.widgets.SetLayout(ctx, "shop-orders", widgets.Layout{Size: "w", Tone: "plain"}); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatal(err)
	}
	if got, err := e.widgets.SetLayout(ctx, "shop-orders", widgets.Layout{Size: "m", Tone: "plain"}); err != nil || got.Face.Title != "medium" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := e.widgets.Define(ctx, "skill:shop", "shop-orders", widgets.Definition{Title: "x"}); err == nil {
		t.Fatal("a function replaced what a view draws")
	}
	if err := e.widgets.Remove(ctx, "", "shop-orders"); err != nil {
		t.Fatal(err)
	}
	e.exec(t, "shop", addOrder, "2", "Bakery", 2, 11)
	e.flush(t)
	if w := e.widget(t, "shop-orders"); !w.Hidden || w.Face.Title != "medium" {
		t.Fatalf("the removed widget came back: %+v", w)
	}
}

func TestWalletItemsFollowTheirView(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.save(t, "shop", files(scripthost.Files{"wallet.ts": walletFile}))
	e.approve(t, "shop")
	e.flush(t)
	e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 10)
	e.exec(t, "shop", addOrder, "2", "Bakery", 2, 11)
	e.flush(t)
	list := func(kind wallet.Kind) []wallet.WalletItem {
		t.Helper()
		l, err := e.wallet.List(ctx, kind, "", "", 50, true)
		if err != nil {
			t.Fatal(err)
		}
		return l.Items
	}
	if cards, offers := list("card"), list("offer"); len(cards) != 2 || len(offers) != 2 || cards[0].By.Kind != "skill" {
		t.Fatalf("%+v %+v %+v", cards, offers, e.state(t, "shop"))
	}
	if s := e.state(t, "shop"); s.Items != 2 || s.Kind != "wallet" || s.Error != "" {
		t.Fatalf("%+v", s)
	}
	tables, err := e.views.Tables(ctx)
	if err != nil || tables["shop"]["Corner"].View != "shops" || !tables["shop"]["Corner"].Inline {
		t.Fatalf("%+v %v", tables, err)
	}
	p, err := e.views.Page(ctx, views.TableRequest{Skill: "shop", View: "shops", Item: "Corner"})
	if err != nil || p.Total != 1 || p.Rows[0][0] != 4.5 || p.Row == nil || p.Row.Amount != "sum" {
		t.Fatalf("%+v %v", p, err)
	}
	e.exec(t, "shop", "UPDATE orders SET shop = 'wal_bad' WHERE id = '1'")
	e.flush(t)
	if s := e.state(t, "shop"); s.Error == "" || len(list("card")) != 2 {
		t.Fatalf("%+v", s)
	}
	e.exec(t, "shop", "DELETE FROM orders WHERE id = '1'")
	e.flush(t)
	if cards := list("card"); len(cards) != 1 || cards[0].Title != "Bakery" {
		t.Fatalf("%+v", cards)
	}
	if err := e.svc.Delete(ctx, "shop", "Owner"); err != nil {
		t.Fatal(err)
	}
	e.flush(t)
	if cards := list("card"); len(cards) != 0 {
		t.Fatalf("%+v", cards)
	}
}

func TestABigTableIsPagedByTheServer(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	e.flush(t)
	for i, shop := range []string{"Corner", "Bakery", "Corner Deli"} {
		e.exec(t, "shop", addOrder, string(rune('1'+i)), shop, float64(i), i)
	}
	e.exec(t, "shop", "INSERT INTO lines (order_id, name) VALUES ('2', 'Bread'), ('3', 'Soup')")
	e.flush(t)
	e.host.away = true
	calls := e.host.calls
	ask := views.TableRequest{Skill: "shop", View: "orders", Size: "s", Limit: 2}
	p, err := e.views.Page(ctx, ask)
	if err != nil || p.Total != 3 || len(p.Rows) != 2 || p.Rows[0][0] != "Corner Deli" || len(p.Rows[0]) != 3 || p.Keys[0] != "3" || !p.Search || p.Columns[2].Label != "at" {
		t.Fatalf("%+v %v", p, err)
	}
	ask.Search, ask.Filter = "corner", []agentdata.RowFilter{{Column: "sum", Op: "to", Value: 1.0}}
	if p, err = e.views.Page(ctx, ask); err != nil || p.Total != 1 || p.Rows[0][0] != "Corner" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = e.views.Page(ctx, views.TableRequest{Skill: "shop", View: "orders", Parent: "2"}); err != nil || p.Total != 1 || p.Rows[0][0] != "Bread" || p.Keys != nil || p.Title != "Items" {
		t.Fatalf("%+v %v", p, err)
	}
	for name, bad := range map[string]views.TableRequest{
		"another view":  {Skill: "shop", View: "x"},
		"another skill": {Skill: "x", View: "orders"},
		"a column that is not offered as a filter": {Skill: "shop", View: "orders", Filter: []agentdata.RowFilter{{Column: "id", Op: "is", Value: "1"}}},
		"an order by a hidden column":              {Skill: "shop", View: "orders", Order: &agentdata.RowOrder{Column: "id"}},
		"a list as the parent":                     {Skill: "shop", View: "orders", Parent: []any{"1"}},
	} {
		if _, err := e.views.Page(ctx, bad); !errors.Is(err, views.ErrInvalid) && !errors.Is(err, views.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if e.host.calls != calls {
		t.Fatal("a page woke the runner")
	}
}

func TestATableOfAnotherSkillNeedsTheOwnersWord(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.save(t, "shop", files(nil))
	e.approve(t, "shop")
	e.exec(t, "shop", "CREATE TABLE orders (id TEXT, sum REAL)")
	e.exec(t, "shop", "INSERT INTO orders VALUES ('1', 4.5)")
	report := func(reads string) scripthost.Files {
		return scripthost.Files{"index.ts": `import { defineWidget, db } from "popcan"
export const meta = { name: "Report", description: "d" }
export const sums = defineWidget({ sizes: ["s"], reads: [` + reads + `], render: () => ({
  title: "Sums", face: { big: "1" }, table: { skill: "shop", table: "orders", columns: ["sum"] },
}) })
`}
	}
	e.save(t, "report", report(""))
	e.approve(t, "report")
	e.flush(t)
	if s := e.state(t, "report"); !strings.Contains(s.Error, "reads") {
		t.Fatalf("%+v", s)
	}
	e.save(t, "report", report(`"shop"`))
	e.approve(t, "report")
	e.flush(t)
	ask := views.TableRequest{Skill: "report", View: "sums"}
	if p, err := e.views.Page(ctx, ask); err != nil || p.Total != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	at := e.host.calls
	e.exec(t, "shop", "INSERT INTO orders VALUES ('2', 1)")
	e.flush(t)
	if e.host.calls != at+1 {
		t.Fatal("a view that reads another skill did not follow its data")
	}
	if _, err := e.svc.Revoke(ctx, "report", "sums"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.views.Page(ctx, ask); !errors.Is(err, views.ErrNotFound) {
		t.Fatalf("read after the owner took the right back: %v", err)
	}
}

func TestViewsWaitForTheRuntime(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	e.host.away = true
	if !e.views.Flush(t.Context()) {
		t.Fatal("the caller is not told to come back")
	}
	if l, _ := e.views.List(t.Context(), ""); len(l) != 0 {
		t.Fatalf("a runtime that starts is not the view's fault: %+v", l)
	}
	e.host.away = false
	e.flush(t)
	e.widget(t, "shop-orders")
}

func TestAFailureShowsNoSecret(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": strings.Replace(widgetFile, "const n =", `throw new Error("got s3cret"); const n =`, 1)}))
	e.approve(t, "shop")
	e.flush(t)
	if s := e.state(t, "shop"); !strings.Contains(s.Error, "got ***") {
		t.Fatalf("%+v", s)
	}
}

func TestRunDrawsAfterABurstOfWrites(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.views.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if w, err := e.widgets.Get(ctx, "shop-orders"); err == nil && w.Face.Big == "0" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("nothing was drawn")
}
