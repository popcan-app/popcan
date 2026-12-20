import { defineDatabase, defineWidget, action, useRow, useClock, Face, Figure, Button } from "popcan/widgets"

export const meta = { name: "Water" }

export const db = defineDatabase([`create table cups (id integer primary key, at integer not null)`])

export const drink = action({ mutates: true }, () => {
  db.exec("insert into cups (at) values (?)", [Date.now()])
})

export default defineWidget({
  title: "Water",
  sizes: ["s", "m"],
  config: { goal: 8 },
  dependsOn: { clock: "15m" },
  render({ size, config }) {
    const clock = useClock()
    const since = clock.now - (clock.hour * 60 + clock.minute) * 60_000
    const n = useRow<{ n: number }>(db, "select count(*) n from cups where at >= ?", [since])?.n ?? 0
    return (
      <Face layout={size === "s" ? "plain" : "split"} palette="sea" big={`${n}/${config.goal}`} label="Glasses today">
        <Figure kind="ring" label="Glasses today" value={n} max={config.goal} />
        <Button label="Drink" icon="plus" action={drink} />
      </Face>
    )
  },
})
