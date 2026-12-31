import { defineDatabase } from "popcan"

export const data = defineDatabase({
  migrations: ["create table promos (title text primary key, until text)"],
  tables: { promos: { columns: { title: "text", until: "text" }, key: "title" } },
})
