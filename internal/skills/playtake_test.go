package skills_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

// acting is a phone whose app does something when it is touched.
type acting struct {
	*fake.Devices
	on func(ctx context.Context, sel agenttools.Selector)
}

func (a acting) Act(ctx context.Context, display int, sel agenttools.Selector, act agenttools.Action) error {
	err := a.Devices.Act(ctx, display, sel, act)
	if err == nil && a.on != nil {
		a.on(ctx, sel)
	}
	return err
}

type letters struct{ list []skills.MailBody }

func (l letters) Search(context.Context, skills.CommCaller, skills.MailQuery) ([]skills.MailSummary, error) {
	var out []skills.MailSummary
	for _, m := range l.list {
		out = append(out, skills.MailSummary{ID: m.ID, From: m.From, Subject: m.Subject, Date: m.Date, Snippet: m.Text[:min(40, len(m.Text))]})
	}
	return out, nil
}

func (l letters) Read(_ context.Context, _ skills.CommCaller, id string) (skills.MailBody, error) {
	for _, m := range l.list {
		if m.ID == id {
			return m, nil
		}
	}
	return skills.MailBody{}, skills.ErrCommNotFound
}

func (letters) Send(context.Context, skills.CommCaller, skills.MailDraft) (skills.SendResult, error) {
	return skills.SendResult{}, skills.ErrCommFailed
}

func (letters) Reply(context.Context, skills.CommCaller, string, string) (skills.SendResult, error) {
	return skills.SendResult{}, skills.ErrCommFailed
}

// recorded is a real run of a function: its tape as a take, and what it returned.
type recorded struct {
	svc   *skills.Service
	files scripthost.Files
	take  takes.Take
	// planted must not survive the cleaning.
	planted []string
}

type scene struct {
	slug, fn string
	files    scripthost.Files
	params   string
	planted  []string
	tree     agenttools.UINode
	on       func(d *fake.Devices, ring *traffic.Ring, work string, sel agenttools.Selector)
	fetch    func(ctx context.Context, req fetch.Request) (fetch.Response, error)
	mail     []skills.MailBody
}

func record(t *testing.T, sc scene) recorded {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	d := fake.New()
	d.SetTree(sc.tree)
	d.AddApp("com.maple.shop.example", "Maple")
	ring := traffic.NewRing(50)
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	phone := acting{Devices: d, on: func(ctx context.Context, sel agenttools.Selector) {
		if w, ok := work.From(ctx); ok && sc.on != nil {
			sc.on(d, ring, w.ID, sel)
		}
	}}
	deps := skills.Deps{
		Devices: phone, WebContent: fake.WebContent{}, Traffic: ring, Traces: trace.New(st.Q, t.TempDir(), clock), Data: data, Fetch: sc.fetch, Mail: letters{sc.mail},
		HTTPPolicy: func(context.Context) fetch.Policy { return fetch.Policy{HTTPSOnly: true} },
	}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), deps, clock)
	if _, err := svc.Save(t.Context(), sc.slug, sc.files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, svc, sc.slug)
	works := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, err := works.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer works.End(w)
	out, err := svc.Call(work.With(t.Context(), w), owner, sc.slug+"#"+sc.fn, json.RawMessage(sc.params), skills.Hooks{RunID: "run_1", Scratch: true})
	if err != nil {
		t.Fatal(err)
	}
	take, err := svc.Take(t.Context(), w.ID, "run_1")
	if err != nil {
		t.Fatal(err)
	}
	var back, now any
	if json.Unmarshal(out, &back) != nil || json.Unmarshal(take.Returns, &now) != nil || !reflect.DeepEqual(back, now) {
		t.Fatalf("the take returns %s, the run %s", take.Returns, out)
	}
	return recorded{svc: svc, files: sc.files, take: take, planted: sc.planted}
}

func (r recorded) cleaned(ctx context.Context) (takes.Take, error) {
	made, _, err := check.MakeTake(ctx, r.svc, takes.NewCleaner(r.files, nil), r.files, r.take)
	if err != nil {
		return made, err
	}
	b, _ := json.Marshal(made)
	for _, p := range r.planted {
		if strings.Contains(strings.ToLower(string(b)), strings.ToLower(p)) {
			return made, fmt.Errorf("%q stayed", p)
		}
	}
	return made, nil
}

func promoScene(t *testing.T, answers bool) scene {
	files := maps.Clone(exampleFiles(t))
	if !answers {
		files["promos.ts"] = strings.Replace(files["promos.ts"], "{ since }", "{ since, timeoutMs: 50 }", 1)
	}
	var tree agenttools.UINode
	if err := json.Unmarshal([]byte(files["fixtures/ui.json"]), &tree); err != nil {
		t.Fatal(err)
	}
	sc := scene{slug: exampleSlug, fn: "promos", files: files, tree: tree, planted: []string{"Milk", "Rye", "bread", "0.99", "2026-01-18"}}
	if answers {
		sc.on = func(_ *fake.Devices, ring *traffic.Ring, wk string, _ agenttools.Selector) {
			ring.Add(traffic.Flow{
				Work: wk, Package: "com.greenleaf.example", Method: "GET", URL: "https://api.greenleaf.example/v2/promos?customer=88123407", Host: "api.greenleaf.example", Status: 200, Decrypted: true,
				RespHead: map[string]string{"content-type": "application/json"},
				RespBody: []byte(`{"items":[{"id":"p1","title":" Milk 1 L for 0.99 ","ends":"2026-01-18"},{"id":"p2","title":"Rye bread -20%"}]}`),
			})
		}
		sc.planted = append(sc.planted, "88123407")
	}
	return sc
}

const parcelsSkill = `import { checkpoint, db, fn, http, s } from "popcan"
import { defineDatabase } from "popcan"

const data = defineDatabase({
  migrations: ["create table parcels (id text primary key, shop text, state text, day text)"],
  tables: { parcels: { columns: { id: "text", shop: "text", state: "text", day: "text" }, key: "id" } },
})

export const meta = { name: "Parcels", hosts: ["api.parcels.example"], needs: ["net", "db"] }

const base = "https://api.parcels.example"
const States: Record<string, string> = { in_transit: "On its way", delivered: "Delivered" }

function get(path: string) {
  const res = http.fetch(base + path, { headers: { accept: "application/json" } })
  if (res.status !== 200) throw new Error("HTTP " + res.status)
  if (!String(res.headers["content-type"]).includes("json")) throw new Error("no JSON")
  return JSON.parse(res.body)
}

export const list = fn(
  {
    why: "Parcels that are on their way", needs: ["net", "db"], mutates: true,
    params: s.object({ postcode: s.string() }),
    returns: s.object({ open: s.number(), parcels: s.array(s.object({ id: s.string(), shop: s.string(), state: s.string(), day: s.string(), cents: s.number() })) }),
  },
  ({ postcode }) => {
    const page = get("/v1/shipments?zip=" + encodeURIComponent(postcode) + "&limit=20")
    const parcels = page.shipments.map((p: any) => {
      const more = get("/v1/shipments/" + p.trackingNumber)
      const eta = new Date(more.eta)
      if (Number.isNaN(eta.getTime())) throw new Error("no date")
      const euros = String(more.price).match(/^(\d+)[.,](\d{2}) EUR$/)
      if (!euros) throw new Error("no price")
      return { id: p.trackingNumber, shop: p.sender.name, state: States[p.status] ?? "Unknown", day: eta.toISOString().slice(0, 10), cents: Number(euros[1]) * 100 + Number(euros[2]) }
    })
    parcels.sort((a: any, b: any) => a.day.localeCompare(b.day))
    data.exec("delete from parcels")
    for (const p of parcels) data.tables.parcels.upsert({ id: p.id, shop: p.shop, state: p.state, day: p.day })
    return { open: parcels.filter((p: any) => p.state !== "Delivered").length, parcels }
  },
)
`

func parcelsScene() scene {
	answer := func(url, body string) (fetch.Response, error) {
		return fetch.Response{Status: 200, URL: url, Headers: map[string]string{"content-type": "application/json; charset=utf-8", "set-cookie": "sid=Zk3kd82mdkslq0"}, Body: body, Encoding: "text"}, nil
	}
	return scene{
		slug: "parcels", fn: "list", params: `{"postcode":"10437"}`, files: scripthost.Files{"index.ts": parcelsSkill},
		planted: []string{"10437", "JD014600006281230701", "JD014600009917734412", "Zalando", "Buchhandlung", "Lehmann", "Anna", "Berg", "Kastanienallee", "49.95", "8,40", "2026-12-08", "Zk3kd82mdkslq0", "anna.berg"},
		fetch: func(_ context.Context, req fetch.Request) (fetch.Response, error) {
			switch req.URL {
			case "https://api.parcels.example/v1/shipments?zip=10437&limit=20":
				return answer(req.URL, `{"shipments":[{"trackingNumber":"JD014600006281230701","status":"in_transit","sender":{"name":"Zalando SE"}},{"trackingNumber":"JD014600009917734412","status":"delivered","sender":{"name":"Buchhandlung Lehmann"}}],"total":2}`)
			case "https://api.parcels.example/v1/shipments/JD014600006281230701":
				return answer(req.URL, `{"eta":"2026-12-08T14:30:00.000Z","price":"49.95 EUR","receiver":{"name":"Anna Berg","street":"Kastanienallee 12","mail":"anna.berg@mail.example"}}`)
			case "https://api.parcels.example/v1/shipments/JD014600009917734412":
				return answer(req.URL, `{"eta":"2026-12-03T10:00:00+01:00","price":"8,40 EUR","receiver":{"name":"Anna Berg"}}`)
			}
			return fetch.Response{}, agenttools.ErrNotFound
		},
	}
}

const billsSkill = `import { fn, mail, s } from "popcan"

export const meta = { name: "Bills", needs: ["mail"] }

const Months = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"]

function amount(text: string) {
  const m = text.match(/Total due:\s*€\s?([\d.]+,\d{2})/)
  return m ? Number(m[1].replace(/\./g, "").replace(",", ".")) : null
}

function due(text: string) {
  const m = text.match(/(?:pay by|due on)\s+(\d{1,2}) (\p{L}+) (\d{4})/iu)
  if (!m) return null
  const month = Months.indexOf(m[2]) + 1
  return month ? m[3] + "-" + String(month).padStart(2, "0") + "-" + m[1].padStart(2, "0") : null
}

export const bills = fn(
  {
    why: "Open bills from letters", needs: ["mail"],
    returns: s.array(s.object({ from: s.string(), number: s.string(), amount: s.number(), due: s.string(), late: s.boolean(), days: s.number(), lines: s.array(s.object({ what: s.string(), price: s.number() })) })),
  },
  () => {
    const found = []
    for (const m of mail.search({ query: "invoice", limit: 10 })) {
      if (!/invoice/i.test(m.subject)) continue
      const letter = mail.read(m.id)
      const total = amount(letter.text)
      const day = due(letter.text)
      const number = letter.text.match(/Invoice no\. ([A-Z]{2}-\d+)/)?.[1]
      if (total === null || !day || !number) continue
      const lines = [...letter.text.matchAll(/^- (.+?): € ([\d.]+,\d{2})$/gm)].map((l) => ({ what: l[1], price: Number(l[2].replace(/\./g, "").replace(",", ".")) }))
      const left = Math.round((Date.parse(day) - Date.now()) / 86400000)
      found.push({ from: letter.from.replace(/<.*>/, "").trim(), number, amount: total, due: day, late: left < 0, days: left, lines })
    }
    return found
  },
)
`

func billsScene() scene {
	at := clock().UnixMilli()
	return scene{
		slug: "bills", fn: "bills", files: scripthost.Files{"index.ts": billsSkill},
		planted: []string{"Stadtwerke", "Musterstadt", "Anna", "Berg", "1.284,50", "284,50", "20 December 2026", "SW-7741902", "0171 5550199", "171 5550199", "DE89", "kundenservice", "14 March 1987"},
		mail: []skills.MailBody{
			{ID: "m-501", From: "Stadtwerke Musterstadt <kundenservice@stadtwerke-musterstadt.example>", To: []string{"anna.berg@mail.example"}, Subject: "Your invoice for December", Date: at - 86400000, Text: "Dear Anna Berg,\n\nborn 14 March 1987, customer since 3 May 2011.\nInvoice no. SW-7741902\n- Electricity: € 1.000,00\n- Water, Kastanienallee 12: € 284,50\nTotal due: € 1.284,50\nPlease pay by 20 December 2026 to DE89 3704 0044 0532 0130 00.\nQuestions: +49 171 5550199 or 0171 5550199\n"},
			{ID: "m-502", From: "Dr. Weber <praxis@weber.example>", To: []string{"anna.berg@mail.example"}, Subject: "Invoice", Date: at - 2*86400000, Text: "Invoice no. WB-311\nTotal due: €60,00\nThis was due on 2 December 2026.\n"},
			{ID: "m-503", From: "Oma <oma@family.example>", To: []string{"anna.berg@mail.example"}, Subject: "Hello", Date: at - 3*86400000, Text: "See you on Sunday"},
		},
	}
}

const orderSkill = `import { checkpoint, devices, fn, s, step } from "popcan"

const app = "com.maple.shop.example"

export const meta = { name: "Maple", app, needs: ["devices", "devices.control", "apps:com.maple.shop.example"] }

interface Node { text?: string; desc?: string; resource?: string; children?: Node[] }

function all(n: Node, out: Node[] = []): Node[] {
  out.push(n)
  n.children?.forEach((c) => all(c, out))
  return out
}

const byId = (list: Node[], id: string) => list.filter((n) => n.resource?.endsWith(":id/" + id))

export const last = fn(
  {
    why: "The last order", needs: ["devices", "devices.control", "apps:com.maple.shop.example"], mutates: true,
    params: s.object({ shop: s.string() }),
    returns: s.object({ shop: s.string(), state: s.string(), courier: s.nullable(s.string()), total: s.number(), items: s.array(s.object({ name: s.string(), count: s.number() })) }),
  },
  ({ shop }) => {
    step("Open the orders", () => {
      devices.launch(0, app)
      checkpoint("The tabs are there", { ui: { id: "tab_orders" } })
      devices.act(0, { resource: "tab_orders" }, { kind: "click" })
    })
    const rows = byId(all(devices.tree(0) as Node), "order_shop")
    const row = rows.find((n) => n.text?.toLowerCase().includes(shop.toLowerCase()))
    if (!row) throw new Error("No order from this shop")
    step("Open the order", () => {
      devices.act(0, { text: row.text!, exact: true }, { kind: "click" })
      checkpoint("The order is open", { ui: { id: "order_total" } })
    })
    let nodes = all(devices.tree(0) as Node)
    const state = byId(nodes, "order_state")[0]?.text ?? ""
    let courier: string | null = null
    if (state.startsWith("On the way")) {
      devices.act(0, { text: "Show courier" }, { kind: "click" })
      nodes = all(devices.tree(0) as Node)
      courier = nodes.find((n) => n.desc?.startsWith("Courier "))?.desc?.slice(8) ?? null
    }
    const total = Number(byId(nodes, "order_total")[0].text!.replace(/[^\d,]/g, "").replace(",", "."))
    const items = byId(nodes, "item").map((n) => {
      const m = n.text!.match(/^(\d+) × (.+)$/)!
      return { name: m[2], count: Number(m[1]) }
    })
    return { shop: row.text!, state: state.startsWith("On the way") ? "coming" : "done", courier, total, items }
  },
)
`

func orderScene() scene {
	const pkg = "com.maple.shop.example"
	node := func(id, text string) agenttools.UINode {
		n := agenttools.UINode{Class: "android.widget.TextView", Text: text, Package: pkg, Bounds: [4]int{0, 120, 1080, 260}}
		if id != "" {
			n.Resource = pkg + ":id/" + id
		}
		return n
	}
	screen := func(n ...agenttools.UINode) agenttools.UINode {
		return agenttools.UINode{Class: "android.widget.FrameLayout", Package: pkg, Bounds: [4]int{0, 0, 1080, 2400}, Children: append(n, node("tab_orders", "Orders"))}
	}
	order := []agenttools.UINode{
		node("order_state", "On the way, about 18:40"), node("", "Kastanienallee 12, 10435 Berlin"), node("", "Show courier"),
		node("item", "2 × Pho Bo"), node("item", "1 × Summer rolls for Anna"), node("order_total", "€ 34,70"),
	}
	return scene{
		slug: "com-maple-shop-example", fn: "last", params: `{"shop":"saigon"}`, files: scripthost.Files{"index.ts": orderSkill},
		tree:    screen(node("", "Hello, Anna Berg"), node("order_shop", "Bella Napoli")),
		planted: []string{"Saigon", "Anna", "Berg", "Napoli", "Kastanienallee", "10435", "Berlin", "Mehmet", "34,70", "Pho", "Summer"},
		on: func(d *fake.Devices, _ *traffic.Ring, _ string, sel agenttools.Selector) {
			switch {
			case strings.HasSuffix(sel.Resource, "tab_orders"):
				d.SetTree(screen(node("order_shop", "Bella Napoli"), node("", "12 January"), node("order_shop", "Little Saigon Kitchen"), node("", "15 January")))
			case sel.Text == "Little Saigon Kitchen":
				d.SetTree(screen(order...))
			case sel.Text == "Show courier":
				n := node("", "")
				n.Desc = "Courier Mehmet Y."
				d.SetTree(screen(append(order, n)...))
			}
		},
	}
}

// Stand-ins are random, so each run is cleaned more than once.
const rounds = 10

func TestFiveRunsReplayAfterCleaning(t *testing.T) {
	t.Parallel()
	for name, sc := range map[string]scene{
		"the example by its response": promoScene(t, true), "the example by its screen": promoScene(t, false),
		"a list over http": parcelsScene(), "a letter with amounts and dates": billsScene(), "several screens": orderScene(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := record(t, sc)
			for i := range rounds {
				made, err := r.cleaned(t.Context())
				after, _ := json.Marshal(made)
				if err != nil {
					t.Fatalf("round %d: %v\nreal %s\ntake %s", i, err, r.take.Returns, after)
				}
			}
		})
	}
}

func TestWhatAReplayNotices(t *testing.T) {
	t.Parallel()
	r := record(t, orderScene())
	made, err := r.cleaned(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := record(t, parcelsScene())
	parcels, err := p.cleaned(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		r        recorded
		take     takes.Take
		from, to string
		want     string
	}{
		"a parser that breaks":        {r, made, `/^(\d+) × (.+)$/`, `/^(\d+) × (.)/`, "returns something else than the take: $.items[0].name"},
		"a tap that is missing":       {r, made, `devices.act(0, { text: "Show courier" }, { kind: "click" })`, ``, "the end of the function"},
		"a tap somewhere else":        {r, made, `{ text: "Show courier" }`, `{ text: "Show map" }`, `recorded devices.act(0,{`},
		"one more look at the screen": {r, made, `const rows =`, `devices.tree(0); const rows =`, ""},
		"a new checkpoint":            {r, made, `const rows =`, `checkpoint("More", { ui: { id: "x" } }); const rows =`, `got checkpoint("More")`},
		"one more column": {
			p, parcels, `create table parcels (id text primary key, shop text, state text, day text)"]`,
			`create table parcels (id text primary key, shop text, state text, day text)", "alter table parcels add column seen text"]`, "",
		},
		"another address": {p, parcels, `"&limit=20"`, `"&limit=30"`, "no recorded answer to http.fetch("},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := maps.Clone(c.r.files)
			files["index.ts"] = strings.Replace(files["index.ts"], c.from, c.to, 1)
			if files["index.ts"] == c.r.files["index.ts"] {
				t.Fatal("nothing changed")
			}
			res, _ := c.r.svc.PlayTake(t.Context(), files, c.take, takes.Loose)
			if res.OK != (c.want == "") || !strings.Contains(res.Diverged+res.Error, c.want) {
				t.Fatalf("%+v", res)
			}
		})
	}
}

func TestAReplayHasOneClockAndNoChance(t *testing.T) {
	t.Parallel()
	svc := skills.New(nil, nil, runnertest.New(t), skills.Deps{Scratch: t.TempDir()}, clock)
	files := scripthost.Files{"index.ts": `import { fn } from "popcan"
export const meta = { name: "A" }
export const roll = fn({ why: "Rolls" }, () => [Math.random(), new Date().toISOString().slice(0, 10)])
`}
	take := takes.Take{Format: takes.Format, Ref: "a#roll", On: "2026-12-30", Returns: json.RawMessage(`[0,"2026-12-30"]`)}
	_, made := svc.PlayTake(t.Context(), files, take, takes.Follow)
	if take.Returns = made.Returns; !strings.Contains(string(take.Returns), "2026-12-30") {
		t.Fatalf("%+v", made)
	}
	if res, _ := svc.PlayTake(t.Context(), files, take, takes.Loose); !res.OK {
		t.Fatalf("%+v", res)
	}
	take.Ref = "nothing"
	if res, _ := svc.PlayTake(t.Context(), files, take, takes.Loose); res.OK || res.Error == "" {
		t.Fatalf("%+v", res)
	}
}

func TestAReplayRepeatsTheWordsOfARealError(t *testing.T) {
	t.Parallel()
	r := record(t, scene{slug: "letters", fn: "peek", params: `{}`, files: scripthost.Files{"index.ts": `import { fn, mail } from "popcan"
export const meta = { name: "Letters" }
export const peek = fn({ why: "Looks for a letter", needs: ["mail"] }, () => {
  try {
    return { text: mail.read("gone").text }
  } catch (e) {
    return { text: String((e as Error).message) }
  }
})
`}})
	if res, _ := r.svc.PlayTake(t.Context(), r.files, r.take, takes.Loose); !res.OK {
		t.Fatalf("%+v\nreal %s", res, r.take.Returns)
	}
}
