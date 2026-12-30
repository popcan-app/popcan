import { defineWidget } from "popcan"
import { Face } from "popcan/widgets"
import { data } from "./db"

export const today = defineWidget({
  sizes: ["s", "m"],
  db: data,
  render: ({ db }) => <Face big={String(db.tables.promos.count())} label="Promos now" />,
})
