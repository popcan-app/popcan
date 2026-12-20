import {
  defineDatabase,
  defineWidget,
  definePage,
  action,
  useRows,
  useAction,
  openPage,
  Widget,
  Face,
  Check,
  Button,
  Heading,
  Table,
} from "popcan/widgets"

export const meta = { name: "Shopping" }

export const db = defineDatabase([
  `create table items (id integer primary key, title text not null, done integer not null default 0)`,
])

export const tick = action({ mutates: true }, (_, { id, done }: { id: string; done: boolean }) => {
  db.exec("update items set done = ? where id = ?", [done ? 1 : 0, Number(id)])
})

export const add = action({ mutates: true }, (_, { title }: { title: string }) => {
  db.exec("insert into items (title) values (?)", [title.trim().slice(0, 80)])
})

export const list = definePage({
  name: "add",
  title: "Shopping list",
  render() {
    return (
      <>
        <Heading>Shopping list</Heading>
        <Button
          label="Add"
          action={add}
          fields={[{ kind: "text", name: "title", label: "Item", required: true, maxLength: 80 }]}
        />
        <Table table="items" columns={["title", { name: "done", kind: "bool" }]} order="done" rowKey="id" />
      </>
    )
  },
})

export default defineWidget({
  title: "Shopping",
  sizes: ["m", "l"],
  render({ size }) {
    const items = useRows<{ id: number; title: string; done: number }>(
      db,
      "select id, title, done from items order by done, id limit ?",
      [size === "m" ? 4 : 8],
    )
    const left = items.filter((i) => !i.done).length
    return (
      <Widget title="Shopping">
        <Face layout="plain" palette="kraft" big={String(left)} label="to buy">
          <Button label="Add" icon="plus" action={openPage("add")} />
        </Face>
        <Check
          id="items"
          items={items.map((i) => ({ id: String(i.id), title: i.title, done: i.done === 1 }))}
          empty="Nothing to buy"
          action={useAction(tick)}
        />
      </Widget>
    )
  },
})
