import {
  defineDatabase,
  defineWidget,
  definePage,
  action,
  useRows,
  useRow,
  useClock,
  openPage,
  Face,
  Figure,
  Button,
  Heading,
  Stats,
  Stat,
  Chart,
  Table,
} from "popcan/widgets"

export const meta = { name: "Expenses" }

export const db = defineDatabase([
  `create table expenses (id integer primary key, day text not null, amount real not null, what text not null)`,
])

export const add = action({ mutates: true }, (_, { amount, what }: { amount: number; what: string }) => {
  db.exec("insert into expenses (day, amount, what) values (?, ?, ?)", [
    new Date().toISOString().slice(0, 10),
    amount,
    what.trim().slice(0, 80),
  ])
})

const byWeek = (month?: string) =>
  useRows<{ week: number; sum: number }>(
    db,
    "select (cast(substr(day, 9, 2) as integer) - 1) / 7 week, sum(amount) sum from expenses where substr(day, 1, 7) = coalesce(?, strftime('%Y-%m', 'now')) group by week order by week",
    [month ?? null],
  )

const weeks = (rows: { week: number; sum: number }[]) =>
  [0, 1, 2, 3, 4].map((w) => rows.find((r) => r.week === w)?.sum ?? 0)

export const month = definePage({
  name: "month",
  title: "Expenses",
  render() {
    const total = useRow<{ sum: number; n: number }>(
      db,
      "select coalesce(sum(amount), 0) sum, count(*) n from expenses where day >= date('now', 'start of month')",
    )
    const values = weeks(byWeek())
    return (
      <>
        <Heading>This month</Heading>
        <Stats>
          <Stat value={(total?.sum ?? 0).toFixed(2)} caption="Spent" />
          <Stat value={String(total?.n ?? 0)} caption="Expenses" />
        </Stats>
        <Chart kind="bar" values={values} labels={["W1", "W2", "W3", "W4", "W5"]} label="Spent per week" />
        <Button
          label="Add"
          action={add}
          fields={[
            { kind: "number", name: "amount", label: "Amount", required: true, min: 0 },
            { kind: "text", name: "what", label: "For", required: true, maxLength: 80 },
          ]}
        />
        <Table
          table="expenses"
          columns={[{ name: "day", kind: "date" }, "what", { name: "amount", kind: "number" }]}
          order="-day"
          rowKey="id"
        />
      </>
    )
  },
})

export default defineWidget({
  title: "Expenses",
  sizes: ["s", "m"],
  dependsOn: { clock: "1h" },
  render({ size }) {
    const values = weeks(byWeek(useClock().date.slice(0, 7)))
    const sum = values.reduce((a, b) => a + b, 0)
    return (
      <Face layout={size === "s" ? "plain" : "split"} palette="rose" big={sum.toFixed(0)} label="spent this month">
        <Figure kind="bars" label="Spent per week" values={values} labels={["1", "2", "3", "4", "5"]} />
        <Button label="Open" quiet action={openPage("month")} />
      </Face>
    )
  },
})
