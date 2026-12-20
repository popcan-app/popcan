import { defineDatabase, defineWidget, action, useRow, openPage, Face, Button } from "popcan/widgets"

export const meta = { name: "Photo notes" }

export const db = defineDatabase([
  `create table notes (id integer primary key, asset text not null, at integer not null)`,
])

export const keep = action({ mutates: true }, (_, { asset }: { asset: string }) => {
  db.exec("insert into notes (asset, at) values (?, ?)", [asset, Date.now()])
})

export { add } from "./pages/add.tsx"
export { all } from "./pages/all.tsx"

export default defineWidget({
  title: "Photo notes",
  sizes: ["s"],
  render() {
    const n = useRow<{ n: number }>(db, "select count(*) n from notes")?.n ?? 0
    return (
      <Face layout="plain" palette="blue" picture={{ icon: "ms:photo_camera" }} big={String(n)} label="photos">
        <Button label="Add" icon="camera" action={openPage("add")} />
        <Button label="All" quiet action={openPage("all")} />
      </Face>
    )
  },
})
