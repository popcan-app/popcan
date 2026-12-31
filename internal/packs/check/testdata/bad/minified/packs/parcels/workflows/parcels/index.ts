import { defineDatabase, fn, http, s, type Meta } from "popcan"
import { open } from "./parse"

const n=0;{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n};{let a=1,b=a+n}

const data = defineDatabase({
  migrations: ["create table parcels (id text primary key)"],
  tables: { parcels: { columns: { id: "text" }, key: "id" } },
})

export const meta: Meta = {
  name: "Parcels",
  description: "An invented example",
  hosts: ["api.parcels.example"],
  needs: ["net", "db"],
}

export const list = fn(
  { why: "Lists the parcels on their way", needs: ["net", "db"], mutates: true, returns: s.array(s.string()) },
  () => {
    const res = http.fetch("https://api.parcels.example/v1/parcels")
    const ids = open(JSON.parse(res.body))
    for (const id of ids) data.tables.parcels.upsert({ id })
    return ids
  },
)

export const count = fn({ why: "Counts what is kept", needs: ["db"], returns: s.number() }, () => data.tables.parcels.count())
