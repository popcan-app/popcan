import { columnTypeOf, type BlobValue, type CellValue, type DataColumn } from "@popcan/ui"
import type { Column, OwnerInfo, Task } from "../api/api.gen"

export function toCell(v: unknown): CellValue {
  if (v === null || v === undefined) return null
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return v
  if (typeof v === "object" && !Array.isArray(v)) {
    const o = v as Record<string, unknown>
    const size = o["$blob"]
    if (typeof size === "number" && Number.isFinite(size) && size >= 0) {
      const blob: BlobValue = { type: "blob", size }
      const mime = o["$mime"]
      if (typeof mime === "string" && /^[a-z]+\/[a-z0-9.+-]{1,64}$/.test(mime)) blob.mime = mime
      const head = typeof o["$head"] === "string" ? decodeHead(o["$head"]) : undefined
      if (head) blob.bytes = head
      return blob
    }
  }
  return JSON.stringify(v)
}

function decodeHead(b64: string): Uint8Array | undefined {
  if (b64.length > 1024) return undefined
  try {
    return Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
  } catch {
    return undefined
  }
}

export function toRows(rows: readonly (readonly unknown[])[]): CellValue[][] {
  return rows.map((r) => r.map(toCell))
}

const timeName = /(^|_)(at|time|ts)$/

export function columnsOf(cols: readonly Column[]): DataColumn[] {
  return cols.map((c) => {
    let type = columnTypeOf(c.type)
    if (type === "integer" && timeName.test(c.name)) type = "time"
    return { name: c.name, type, declaredType: c.type || undefined, primaryKey: c.pk, notNull: c.notNull }
  })
}

export function resultColumns(names: readonly string[], rows: readonly (readonly CellValue[])[]): DataColumn[] {
  return names.map((name, i) => {
    let type: DataColumn["type"] = "text"
    for (const r of rows) {
      const v = r[i]
      if (v === null || v === undefined) continue
      if (typeof v === "number") type = Number.isInteger(v) ? "integer" : "real"
      else if (typeof v === "object") type = "blob"
      break
    }
    return { name, type }
  })
}

export type Group = "task" | "skill" | "agent"

export function ownerName(o: OwnerInfo, tasks: readonly Task[] | undefined): string {
  if (o.owner.kind === "task") return tasks?.find((t) => t.id === o.owner.id)?.name ?? o.owner.id
  return o.owner.id
}

export function ownerKey(o: OwnerInfo): string {
  return `${o.owner.kind}/${o.owner.id}`
}

export function filterOwners(owners: readonly OwnerInfo[], q: string, tasks: readonly Task[] | undefined): OwnerInfo[] {
  const needle = q.trim().toLowerCase()
  if (!needle) return [...owners]
  return owners.filter(
    (o) =>
      ownerName(o, tasks).toLowerCase().includes(needle) || o.files.some((f) => f.name.toLowerCase().includes(needle)),
  )
}
