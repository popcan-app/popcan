import { defineDatabase, defineWidget, action, useRow, useClock, Widget, Face, Timer, Button } from "popcan/widgets"

export const meta = { name: "Focus" }

export const db = defineDatabase([
  `create table sessions (id integer primary key, ends integer not null, minutes integer not null)`,
])

export const start = action({ mutates: true }, ({ config }) => {
  db.exec("insert into sessions (ends, minutes) values (?, ?)", [Date.now() + config.minutes * 60_000, config.minutes])
})

export default defineWidget({
  title: "Focus",
  sizes: ["s", "m"],
  config: { minutes: 25 },
  dependsOn: { clock: "1m" },
  render({ config }) {
    const now = useClock().now
    const last = useRow<{ ends: number; minutes: number }>(
      db,
      "select ends, minutes from sessions order by id desc limit 1",
    )
    const running = last !== undefined && last.ends > now
    const today =
      useRow<{ n: number }>(db, "select count(*) n from sessions where ends > ?", [now - 86_400_000])?.n ?? 0
    return (
      <Widget title="Focus">
        <Face layout="plain" palette="plum" big={String(today)} label="sessions today">
          {!running && <Button label={`Start ${config.minutes} min`} icon="play" action={start} />}
        </Face>
        {running && <Timer label="Focus" ends={last.ends} total={last.minutes * 60_000} done="Time for a break" />}
      </Widget>
    )
  },
})
