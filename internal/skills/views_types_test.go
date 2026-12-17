package skills

import (
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
)

func TestTheSDKTypesKnowViews(t *testing.T) {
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
