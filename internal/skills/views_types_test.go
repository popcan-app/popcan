package skills

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
)

func TestTheSDKTypesKnowViews(t *testing.T) {
	t.Parallel()
	wd, _ := os.Getwd()
	bin := typecheck.Find("", wd)
	if bin == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	tc := typecheck.Checker{Bin: bin, Decls: Declarations}
	good := scripthost.Files{
		"db.ts": `import { defineDatabase } from "popcan"
export const data = defineDatabase({
  migrations: ["CREATE TABLE orders (id TEXT PRIMARY KEY, sum REAL, open INTEGER)", ["CREATE INDEX a ON orders (sum)"]],
  tables: { orders: { columns: { id: "text", sum: "real", open: "bool" }, indexes: ["sum"] } },
})
`,
		"widgets/orders.tsx": `import { defineWidget, db, type ViewTable } from "popcan"
import { Button, Counter, Face, Picture, Row, Size, Widget } from "popcan/widgets"
import { data } from "../db"
const table: ViewTable = { table: "orders", columns: ["id", { name: "sum", kind: "number" }], order: "-sum", key: "id" }
export const orders = defineWidget({
  sizes: ["s", "l"],
  reads: ["bank"],
  config: { title: "Orders" },
  render({ size, config }) {
    const rows = data.tables.orders.find({ open: true }, { orderBy: "sum desc" })
    const total: number = rows.reduce((n, o) => n + o.sum, 0) + db.from("bank").query("main", "SELECT 1").rows.length
    return (
      <Widget title={config.title} table={table}>
        <Face big={String(total)}>
          <Picture kind="icon" icon="check" />
          {size === "l" && rows.map((o) => <Row key={o.id} title={o.id} value={o.sum.toFixed(2)} />)}
          <Button label="Sync" action="shop#sync" />
          <Size at="s" title="now"><Row title="one" /></Size>
        </Face>
        <Counter label="Cups" value={1} />
      </Widget>
    )
  },
})
`,
		"wallet.ts": `import { defineWallet } from "popcan"
import { data } from "./db"
export default defineWallet({ render: () => data.tables.orders.find().map((o) => ({ key: o.id, kind: "card" as const, title: o.id, offers: [{ key: "x", title: "X" }] })) })
`,
		"widgets.test.ts": `import { test, testWidget } from "popcan/test"
import { orders } from "./widgets/orders"
test("fits", () => testWidget(orders))
`,
		"widgets/now.tsx": `import { defineWidget, type Clock } from "popcan"
import { Face, Picture, Widget } from "popcan/widgets"
const said = (c: Clock): string => c.time
export const now = defineWidget({ sizes: ["s"], dependsOn: { clock: "5m", weather: true }, ttl: "1h", render: ({ clock, weather }) => <Widget title="Now"><Face big={said(clock)} detail={weather?.place}>{weather && <Picture kind="scene" scene={weather.now.scene} />}</Face></Widget> })
`,
		"pages/all.tsx": `import { definePage } from "popcan"
import { Ask, Button, Chart, Grid, Heading, Image, Item, Stat, Stats, Tab, Table, Tabs, Text } from "popcan/pages"
import { data as db } from "../db"
export const all = definePage({
  title: "All", icon: "package", config: { top: 3 }, dependsOn: { clock: "1d" },
  load: ({ config }) => db.tables.orders.find({}, { limit: config.top }),
  render: ({ data, clock }) => [
    <Heading>Orders</Heading>, <Text>On {clock.date}: **{data.length}**</Text>,
    <Table id="o" select rowKey="id" table="orders" columns={["id"]} />,
    <Button action="shop#sync" from="o" params={{ n: 1 }}>Cancel</Button>,
    <Tabs><Tab label="One"><Grid id="g" select>{data.map((o) => <Item id={o.id} title={o.id}><Button action="shop#sync">Again</Button></Item>)}</Grid></Tab></Tabs>,
    <Stats label="All"><Stat value="3" /></Stats>, <Chart kind="bar" label="Sums" values={data.map((o) => o.sum)} />,
    <Image src="asset:x" alt="A shop" />, <Ask from="g" text="Which?">Ask</Ask>,
  ],
})
`,
		"pages.test.ts": `import { expect, test, testPage } from "popcan/test"
import { page } from "./pages/one.mdx"
test("draws", async () => { expect((await testPage(page, { weather: null })).title).toBe("One") })
`,
	}
	ps, err := tc.Check(t.Context(), good)
	if err != nil || len(ps) > 0 {
		t.Fatalf("%v %+v", err, ps)
	}
	for name, c := range map[string][2]string{
		"HTML":                  {`<Widget title="A"><div /></Widget>`, "div"},
		"a missing prop":        {`<Widget title="A"><Face><Row /></Face></Widget>`, "title"},
		"an unknown icon":       {`<Widget title="A"><Face><Picture kind="icon" icon="skull" /></Face></Widget>`, "skull"},
		"a number for a string": {`<Widget title="A"><Face big={1} /></Widget>`, "number"},
		"a column that is not":  {`<Widget title={data.tables.orders.find()[0]!.shop} />`, "shop"},
	} {
		f := scripthost.Files{"db.ts": good["db.ts"], "widgets.tsx": `import { defineWidget } from "popcan"
import { Face, Picture, Row, Widget } from "popcan/widgets"
import { data } from "./db"
export const used = [data, Face, Picture, Row]
export const a = defineWidget({ sizes: ["s"], render: () => ` + c[0] + ` })
`}
		ps, err := tc.Check(t.Context(), f)
		if err != nil || len(ps) == 0 || !strings.Contains(ps[0].Message, c[1]) {
			t.Errorf("%s: %v %+v", name, err, ps)
		}
	}
}

func TestTheSDKTypesKnowWidgetModules(t *testing.T) {
	t.Parallel()
	wd, _ := os.Getwd()
	bin := typecheck.Find("", wd)
	if bin == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	tc := typecheck.Checker{Bin: bin, Decls: Declarations}
	good := scripthost.Files{"index.tsx": `import { defineDatabase, defineWidget, definePage, source, action, useSource, useRows, useState, useAction, openPage, Face, Figure, Draw, Picture, Button, Row, Heading, Capture } from "popcan/widgets"

export const meta = { name: "Weather and documents", hosts: ["api.open-meteo.com"] }

export const db = defineDatabase([` + "`create table docs (id integer primary key, asset text not null, code text)`" + `])

export const forecast = source({ every: "30m", retry: "transient" }, async ({ config }) => {
  const r = await fetch(` + "`https://api.open-meteo.com/v1/forecast?latitude=${config.lat}`" + `).then((x) => x.json())
  return { temp: Math.round(r.current.temperature_2m as number), hours: r.hourly.temperature_2m as number[] }
})

export const save = action({ mutates: true }, async ({ db }, { asset, code }: { asset: string; code?: { value: string } }) => {
  db.exec("insert into docs (asset, code) values (?, ?)", [asset, code?.value ?? null])
})

export const scan = definePage({
  name: "scan",
  params: { mode: ["document", "qr"] },
  render({ params }) {
    return (
      <>
        <Heading>{params.mode === "qr" ? "Scan a code" : "Scan a document"}</Heading>
        <Capture mode={params.mode ?? "document"} onResult={save} />
      </>
    )
  },
})

export default defineWidget({
  title: "Weather now",
  sizes: ["s", "m"],
  config: { lat: 52.52 },
  render({ size }) {
    const { data, stale } = useSource(forecast)
    const [open, setOpen] = useState("open", false)
    const [cups, setCups] = useState("cups", 0)
    const [tab, setTab] = useState<"day" | "week">("tab", "day")
    const [picked, pick] = useState("picked", "")
    const [{ n }] = useRows<{ n: number }>(db, "select count(*) n from docs")
    return (
      <Face layout="scene" big={data ? ` + "`${data.temp}°`" + ` : String(n)} note={stale ? "earlier" : undefined}
        picture={size === "m" ? <Figure kind="curve" label="Next hours" values={data?.hours ?? []} /> : { icon: "ms:document_scanner" }}>
        <Picture kind="scene" scene="rain" />
        <Draw shapes={[{ d: "M0 0L256 256", stroke: "ink", width: 4 }]} />
        <Button label="Scan" action={openPage("scan", { mode: "document" })} />
        <Button label="Save" action={useAction(save)} />
        <Row title="Saved" action={save} />
        {open && <Row title={picked} value={String(cups + 1)} action={setCups.step(1, { max: 8 })} />}
        <Row title="More" action={setOpen(!open)} />
        <Row title="Less" action={setOpen.toggle()} />
        <Row title={tab} action={setTab(tab === "day" ? "week" : "day")} />
        <Row title="Pick" action={pick("a-1")} />
      </Face>
    )
  },
})
`}
	ps, err := tc.Check(t.Context(), good)
	if err != nil || len(ps) > 0 {
		t.Fatalf("%v %+v", err, ps)
	}
	for name, src := range map[string]string{
		"a figure without label": `import { Face, Figure, defineWidget } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => <Face><Figure kind="ring" value={1} /></Face> })
`,
		"a tap on the face": `import { Face, defineWidget } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => <Face onTap="x#y" /> })
`,
		"a draw with paths": `import { Face, Draw, defineWidget } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => <Face><Draw paths={["M0 0"]} /></Face> })
`,
		"a value of another type": `import { Face, Button, defineWidget, useState } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => { const [, set] = useState("n", 1); return <Face><Button label="A" action={set(true)} /></Face> } })
`,
		"a step of a flag": `import { Face, Button, defineWidget, useState } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => { const [, set] = useState("n", false); return <Face><Button label="A" action={set.step(1)} /></Face> } })
`,
		"a word not in the union": `import { Face, Button, defineWidget, useState } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => { const [, set] = useState<"a" | "b">("n", "a"); return <Face><Button label="A" action={set("c")} /></Face> } })
`,
		"a setter not called": `import { Face, Button, defineWidget, useState } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => { const [, set] = useState("n", 1); return <Face><Button label="A" action={set} /></Face> } })
`,
		"an object kept": `import { defineWidget, Face, useState } from "popcan/widgets"
export default defineWidget({ sizes: ["s"], render: () => { useState("n", { a: 1 }); return <Face /> } })
`,
		"a source every 5m": `import { source } from "popcan/widgets"
export const s = source({ every: "5m" }, () => 1)
`,
		"a capture of a text": `import { Capture, definePage } from "popcan/widgets"
export const p = definePage({ name: "p", render: () => <Capture mode="qr" onResult="x#y" /> })
`,
	} {
		ps, err := tc.Check(t.Context(), scripthost.Files{"index.tsx": src})
		if err != nil || len(ps) == 0 {
			t.Errorf("%s passed the type check: %v", name, err)
		}
	}
}

func TestMCPCallTypesTheArgumentsOfKnownTools(t *testing.T) {
	t.Parallel()
	wd, _ := os.Getwd()
	bin := typecheck.Find("", wd)
	if bin == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	decls := mcpclient.Declarations("notes", []mcpclient.RuntimeTool{
		{Server: "notes", Tool: "search", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"},"n":{"type":"number"}},"required":["q"]}`)},
		{Server: "notes", Tool: "list", Schema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"number"}}}`)},
	})
	tc := typecheck.Checker{Bin: bin, Decls: Declarations + "\n" + decls}
	head := "import { fn, mcp } from \"popcan\"\nexport const meta = { name: \"N\" }\nexport const f = fn({ why: \"x\", needs: [\"mcp:notes\"] }, () => "
	for call, ok := range map[string]bool{
		`mcp.call("notes", "search", { q: "milk" })`: true,
		`mcp.call("notes", "list")`:                  true,
		`mcp.call("other", "any")`:                   true,
		`mcp.call("notes", "unknown", { x: 1 })`:     true,
		`mcp.call("notes", "search")`:                false,
		`mcp.call("notes", "search", { q: 1 })`:      false,
		`mcp.call("notes", "list", { n: "two" })`:    false,
	} {
		ps, err := tc.Check(t.Context(), scripthost.Files{"index.ts": head + call + ".text)\n"})
		if err != nil || (len(ps) == 0) != ok {
			t.Errorf("%s: %v %+v", call, err, ps)
		}
	}
}
