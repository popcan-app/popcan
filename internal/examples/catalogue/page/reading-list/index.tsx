import {
  defineDatabase,
  defineWidget,
  definePage,
  useRows,
  openPage,
  Face,
  Row,
  Button,
  Heading,
  Tabs,
  Tab,
  Table,
} from "popcan/widgets"

export const meta = { name: "Reading" }

export const db = defineDatabase([
  `create table books (id integer primary key, title text not null, author text not null, done integer not null default 0)`,
])

export const books = definePage({
  name: "books",
  title: "Books",
  render() {
    return (
      <>
        <Heading>Books</Heading>
        <Tabs>
          <Tab label="Reading">
            <Table table="books" columns={["title", "author"]} where={{ done: 0 }} rowKey="id" />
          </Tab>
          <Tab label="Done">
            <Table table="books" columns={["title", "author"]} where={{ done: 1 }} rowKey="id" />
          </Tab>
        </Tabs>
      </>
    )
  },
})

export default defineWidget({
  title: "Reading",
  sizes: ["s", "m"],
  render({ size }) {
    const reading = useRows<{ title: string; author: string }>(
      db,
      "select title, author from books where done = 0 order by id desc limit 3",
    )
    return (
      <Face layout="plain" palette="sand" picture={{ icon: "books" }} big={String(reading.length)} label="reading now">
        {size === "m" && reading.map((b) => <Row key={b.title} title={b.title} detail={b.author} />)}
        <Button label="Books" quiet action={openPage("books")} />
      </Face>
    )
  },
})
