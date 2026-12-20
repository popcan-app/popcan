import { definePage, useRows, Heading, Grid } from "popcan/widgets"
import { db } from "../index.tsx"

export const all = definePage({
  name: "all",
  title: "Photo notes",
  render() {
    const notes = useRows<{ id: number; asset: string; at: number }>(
      db,
      "select id, asset, at from notes order by at desc limit 60",
    )
    return (
      <>
        <Heading>Photos</Heading>
        <Grid
          items={notes.map((n) => ({
            id: String(n.id),
            title: new Date(n.at).toISOString().slice(0, 10),
            image: n.asset,
          }))}
          empty="No photos yet"
        />
      </>
    )
  },
})
