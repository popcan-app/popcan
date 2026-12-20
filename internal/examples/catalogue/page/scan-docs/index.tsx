import {
  defineDatabase,
  defineWidget,
  definePage,
  action,
  useRows,
  openPage,
  Face,
  Button,
  Heading,
  Text,
  Table,
  Capture,
} from "popcan/widgets"

export const meta = { name: "Documents" }

export const db = defineDatabase([
  `create table docs (id integer primary key, asset text not null, code text, at integer not null)`,
])

export const save = action({ mutates: true }, (_, { asset, code }: { asset: string; code?: { value: string } }) => {
  db.exec("insert into docs (asset, code, at) values (?, ?, ?)", [asset, code?.value ?? null, Date.now()])
})

export const scan = definePage({
  name: "scan",
  title: "Scan",
  params: { mode: ["document", "qr"] },
  render({ params }) {
    return (
      <>
        <Heading>{params.mode === "qr" ? "Scan a code" : "Scan a document"}</Heading>
        <Text>The picture is kept, and a code on it is read by the server.</Text>
        <Capture mode={params.mode ?? "document"} onResult={save} />
        <Table table="docs" columns={["id", "code", { name: "at", kind: "date" }]} order="-at" rowKey="id" />
      </>
    )
  },
})

export default defineWidget({
  title: "Documents",
  sizes: ["s", "m"],
  render({ size }) {
    const [{ n }] = useRows<{ n: number }>(db, "select count(*) n from docs")
    return (
      <Face layout="plain" palette="paper" picture={{ icon: "ms:document_scanner" }} big={String(n)} label="Scanned">
        <Button label="Scan" action={openPage("scan", { mode: "document" })} />
        {size === "m" && <Button label="Code" quiet action={openPage("scan", { mode: "qr" })} />}
      </Face>
    )
  },
})
