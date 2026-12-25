import { columnTypeOf, type BlobValue, type CellValue, type DataColumn } from "@popcan/ui"
import type { Column, FileInfo, OwnerInfo, Task } from "../api/api.gen"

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

export type Group = "task" | "skill" | "agent" | "upload" | "page"

export const MAX_UPLOAD_BYTES = 64 << 20
const databaseExt = /\.(db|sqlite|sqlite3|db3)$/i

export function isDatabaseName(name: string): boolean {
  return databaseExt.test(name)
}

export function uploadUrl(name: string): string {
  return `/api/v1/agentdata/upload?${new URLSearchParams({ name: name.slice(0, 255) })}`
}

export function exportUrl(kind: string, id: string, file: string): string {
  return `/api/v1/agentdata/${encodeURIComponent(kind)}/${encodeURIComponent(id)}/files/${encodeURIComponent(file)}/export`
}

export function parseUploaded(text: string): FileInfo | undefined {
  try {
    const v: unknown = JSON.parse(text)
    if (typeof v !== "object" || v === null) return undefined
    const o = v as Record<string, unknown>
    if (typeof o["name"] !== "string" || typeof o["size"] !== "number") return undefined
    return {
      name: o["name"],
      size: o["size"],
      modTime: typeof o["modTime"] === "number" ? o["modTime"] : 0,
      schemaVersion: typeof o["schemaVersion"] === "number" ? o["schemaVersion"] : 0,
    }
  } catch {
    return undefined
  }
}

export function needsApproval(status: number | undefined): boolean {
  return status === 403
}

/** The refused statement the owner may approve: only while it is the one in the editor. */
export function toApprove(refused: string | undefined, shown: string): string | undefined {
  return refused === shown ? refused : undefined
}

export function ownerName(o: OwnerInfo, tasks: readonly Task[] | undefined, uploads = "upload"): string {
  if (o.owner.kind === "upload") return uploads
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
