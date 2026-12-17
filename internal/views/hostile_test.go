package views_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
)

func (e *env) cards(t *testing.T) map[string]wallet.WalletItem {
	t.Helper()
	l, err := e.wallet.List(t.Context(), wallet.KindCard, "", "", 50, true)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]wallet.WalletItem{}
	for _, it := range l.Items {
		out[it.Title] = it
	}
	return out
}

func TestNewCodeTakesNothingAwayBeforeItsApproval(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile, "wallet.ts": walletFile}))
	e.approve(t, "shop")
	e.flush(t)
	e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 10)
	e.flush(t)
	if _, err := e.widgets.SetLayout(t.Context(), "shop-orders", widgets.Layout{Size: "m", Tone: "plain", Position: 7}); err != nil {
		t.Fatal(err)
	}
	card := e.cards(t)["Corner"].ID

	named := strings.Replace(widgetFile, "sizes: [", `id: "shop-orders", sizes: [`, 1)
	e.save(t, "shop", files(scripthost.Files{
		"widgets.tsx": strings.Replace(named, "export const orders", "export const parcels", 1),
		"wallet.ts":   strings.Replace(walletFile, "export const shops", "export const stores", 1),
	}))
	e.flush(t)
	w := e.widget(t, "shop-orders")
	if w.Face.Big != "1" || !strings.Contains(w.ViewError, "approval") {
		t.Fatalf("%+v %q", w.Face, w.ViewError)
	}
	if e.cards(t)["Corner"].ID != card {
		t.Fatal("code the owner has not approved removed a card")
	}
	if _, err := e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "orders", Size: "m"}); err != nil {
		t.Fatal(err)
	}

	e.approve(t, "shop")
	e.flush(t)
	if w = e.widget(t, "shop-orders"); w.ViewError != "" || w.Size != "m" || w.Position != 7 {
		t.Fatalf("a renamed view lost the owner's layout: %+v", w)
	}
	if e.cards(t)["Corner"].ID != card {
		t.Fatal("a renamed view made the card again")
	}
	l, err := e.views.List(t.Context(), "shop")
	if err != nil || len(l) != 2 || l[0].Name != "parcels" || l[1].Name != "stores" {
		t.Fatalf("%+v %v", l, err)
	}
}

const twoWallets = `import { defineWallet } from "popcan"
import { data } from "./db"
const card = (o) => ({ key: o.shop, kind: "card", title: o.shop })
export const a = defineWallet({ render: () => data.tables.orders.find({ at: A }).map(card) })
export const b = defineWallet({ render: () => data.tables.orders.find({ at: B }).map(card) })
`

func TestAnItemMovesFromOneViewToAnother(t *testing.T) {
	for _, swap := range []bool{false, true} {
		e := newEnv(t)
		first, second := strings.NewReplacer("A }", "1 }", "B }", "2 }"), strings.NewReplacer("A }", "2 }", "B }", "1 }")
		if swap {
			first, second = second, first
		}
		e.save(t, "shop", files(scripthost.Files{"wallet.ts": first.Replace(twoWallets)}))
		e.approve(t, "shop")
		e.flush(t)
		e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 1)
		e.flush(t)
		if len(e.cards(t)) != 1 {
			t.Fatal("no card")
		}
		e.save(t, "shop", files(scripthost.Files{"wallet.ts": second.Replace(twoWallets)}))
		e.approve(t, "shop")
		e.flush(t)
		l, err := e.views.List(t.Context(), "shop")
		if err != nil || l[0].Error != "" || l[1].Error != "" || len(e.cards(t)) != 1 {
			t.Fatalf("swap %v: %+v %v %v", swap, l, err, e.cards(t))
		}
	}
}

func TestASkillMadeAgainIsDrawnAgain(t *testing.T) {
	e := newEnv(t)
	plain := `import { defineWidget } from "popcan"
export const note = defineWidget({ sizes: ["s"], render: () => ({ title: "Note", blocks: [{ type: "text", text: "hi" }] }) })
`
	e.save(t, "shop", scripthost.Files{"index.ts": `export const meta = { name: "Shop", description: "d" }`, "widgets.tsx": plain})
	e.approve(t, "shop")
	e.flush(t)
	e.widget(t, "shop-note")
	if err := e.svc.Delete(t.Context(), "shop", "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := e.widgets.RemoveOwner(t.Context(), "skill:shop"); err != nil {
		t.Fatal(err)
	}
	e.save(t, "shop", scripthost.Files{"index.ts": `export const meta = { name: "Shop", description: "d" }`, "widgets.tsx": plain})
	e.approve(t, "shop")
	e.flush(t)
	e.widget(t, "shop-note")
}

func TestANumberOpensAChildThatHoldsItAsText(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"db.ts": strings.Replace(dbFile, "id TEXT PRIMARY KEY, shop", "id INTEGER PRIMARY KEY, shop", 1), "widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	e.flush(t)
	e.exec(t, "shop", addOrder, 5, "Corner", 4.5, 10)
	e.exec(t, "shop", "INSERT INTO lines (order_id, name) VALUES (5, 'Milk')")
	e.flush(t)
	p, err := e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "orders"})
	if err != nil || len(p.Keys) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	p, err = e.views.Page(t.Context(), views.TableRequest{Skill: "shop", View: "orders", Parent: float64(5)})
	if err != nil || p.Total != 1 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestABrokenDatabaseIsTheOwnersToKnow(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(nil))
	e.approve(t, "shop")
	e.exec(t, "shop", "CREATE TABLE orders (id TEXT)")
	e.save(t, "report", scripthost.Files{"index.ts": `import { defineWidget, db } from "popcan"
export const meta = { name: "Report", description: "d" }
export const count = defineWidget({ sizes: ["s"], reads: ["shop"], render: () => ({
  title: "Orders", face: { big: String(db.from("shop").query("main", "SELECT count(*) FROM orders").rows[0][0]) },
}) })
`})
	e.approve(t, "report")
	e.flush(t)
	if err := e.data.Close(); err != nil {
		t.Fatal(err)
	}
	breakFile(t, e.dir+"/skill/shop/main.db")
	e.views.TouchAll()
	e.flush(t)
	if s := e.state(t, "report"); s.Error == "" || s.RenderedAt == 0 {
		t.Fatalf("%+v", s)
	}
	if w := e.widget(t, "report-count"); w.Face.Big != "0" || w.ViewError == "" {
		t.Fatalf("%+v %q", w.Face, w.ViewError)
	}
}

type brokenList struct {
	views.Skills
	down bool
}

func (b *brokenList) List(ctx context.Context) ([]skills.Skill, error) {
	if b.down {
		return nil, skills.ErrStorage
	}
	return b.Skills.List(ctx)
}

func TestATouchOutlivesAStoreThatFails(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": widgetFile}))
	e.approve(t, "shop")
	e.flush(t)
	list := &brokenList{Skills: e.views.Skills, down: true}
	e.views.Skills = list
	e.exec(t, "shop", addOrder, "1", "Corner", 4.5, 10)
	if !e.views.Flush(t.Context()) {
		t.Fatal("the caller is not told to come back")
	}
	list.down = false
	e.flush(t)
	if w := e.widget(t, "shop-orders"); w.Face.Big != "1" {
		t.Fatalf("the write was forgotten: %+v", w.Face)
	}
}

const badViews = `import { defineWidget, db, http } from "popcan"
import { data } from "./db"
const w = (render) => defineWidget({ sizes: ["s"], render })
export const good = w(() => ({ title: "Good", face: { big: "1" } }))
export const huge = w(() => ({ title: "x".repeat(600000), face: { big: "1" } }))
export const loops = w(() => { for (;;); })
export const writes = w(() => { data.exec("DELETE FROM orders"); return { title: "x" } })
export const sneaks = w(() => { data.query("INSERT INTO orders VALUES ('9','x',1,1) RETURNING id"); return { title: "x" } })
export const attaches = w(() => { db.query("main", "ATTACH '/tmp/x.db' AS x"); return { title: "x" } })
export const endless = w(() => { for (let i = 0; i < 201; i++) data.query("SELECT 1"); return { title: "x" } })
export const reaches = w(() => { http.get("https://example.com"); return { title: "x" } })
export const markup = w(() => ({ title: "x", html: "<script>" }))
export const nothing = w(() => null)
export const other = w(() => { db.from("bank").query("main", "SELECT 1"); return { title: "x" } })
export const names = w(() => ({ title: "x", face: { big: "1" }, table: { table: "orders", columns: ["id"], order: "id; DROP TABLE orders" } }))
export const hidden = w(() => ({ title: "x", face: { big: "1" }, table: { table: "sqlite_schema", columns: ["sql"] } }))
export const strange = w(() => ({ title: "x", face: { big: "1" }, table: { skill: "bank", table: "orders", columns: ["id"] } }))
`

func TestBadViewsLeaveTheOthersAlone(t *testing.T) {
	e := newEnv(t)
	e.save(t, "shop", files(scripthost.Files{"widgets.tsx": badViews}))
	e.approve(t, "shop")
	e.exec(t, "shop", "CREATE TABLE IF NOT EXISTS keep (a)")
	e.flush(t)
	l, err := e.views.List(t.Context(), "shop")
	if err != nil || len(l) != 14 {
		t.Fatalf("%d %v", len(l), err)
	}
	for _, v := range l {
		if (v.Name == "good") != (v.Error == "") {
			t.Errorf("%s: %q", v.Name, v.Error)
		}
	}
	if all, _ := e.widgets.List(t.Context(), ""); len(all) != 1 {
		t.Fatalf("%d widgets", len(all))
	}
	r, err := e.data.Query(t.Context(), agentdata.Owner{Kind: "skill", ID: "shop"}, "main", "SELECT count(*) FROM orders", nil, agentdata.ModeRead)
	if err != nil || r.Rows[0][0] != int64(0) {
		t.Fatalf("a view wrote: %v %v", r.Rows, err)
	}
}

func breakFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
}
