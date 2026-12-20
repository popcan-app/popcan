import { defineDatabase, defineWidget, action, useRows, useClock, Face, Figure, Button } from "popcan/widgets"

export const meta = { name: "Habit" }

export const db = defineDatabase([`create table days (day text primary key)`])

export const done = action({ mutates: true }, () => {
  db.exec("insert or ignore into days (day) values (?)", [new Date().toISOString().slice(0, 10)])
})

const back = (date: string, n: number) => new Date(Date.parse(date) - n * 86_400_000).toISOString().slice(0, 10)

export default defineWidget({
  title: "Habit",
  sizes: ["s", "m"],
  config: { habit: "Stretch" },
  dependsOn: { clock: "1h" },
  render({ size, config }) {
    const today = useClock().date
    const week = Array.from({ length: 7 }, (_, i) => back(today, 6 - i))
    const kept = new Set(
      useRows<{ day: string }>(db, "select day from days where day >= ?", [week[0]]).map((r) => r.day),
    )
    const count = week.filter((d) => kept.has(d)).length
    return (
      <Face layout={size === "s" ? "plain" : "split"} palette="lime" big={`${count}/7`} label={config.habit}>
        <Figure
          kind="week"
          label={`${config.habit} this week`}
          values={week.map((d) => (kept.has(d) ? 1 : 0))}
          marks={[6]}
        />
        {!kept.has(today) && <Button label="Done" icon="check" action={done} />}
      </Face>
    )
  },
})
