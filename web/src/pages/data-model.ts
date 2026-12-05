import type { CellValue, DataColumn, Status } from "@popcan/ui"
import type { AppsDataApp, AppsDataDatabase, AppsDataDeviceData } from "../api/api.gen"

export interface Stack {
  key: string
  device: string
  app: AppsDataApp
}

export interface Group {
  device: AppsDataDeviceData
  status: Status
  copiedAt: number
  stacks: Stack[]
}

const devicePattern = /^[a-z][a-z0-9]{1,31}$/
const packagePattern = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$/

export function stackKey(device: string, pkg: string): string {
  return `${device}/${pkg}`
}

export function targetOf(location: string): string | undefined {
  const search = location.includes("?") ? location.slice(location.indexOf("?")) : ""
  const q = new URLSearchParams(search)
  const device = q.get("device") ?? ""
  const pkg = q.get("package") ?? ""
  if (!devicePattern.test(device) || pkg.length > 255 || !packagePattern.test(pkg)) return undefined
  return stackKey(device, pkg)
}

export function appsDataHref(device: string, pkg: string): string {
  return `/apps-data?${new URLSearchParams({ device, package: pkg }).toString()}`
}

export function appName(app: AppsDataApp): string {
  return app.label || app.package
}

export function groupsOf(devices: readonly AppsDataDeviceData[]): Group[] {
  return devices.map((device) => ({
    device,
    status: device.online ? "ok" : "off",
    copiedAt: device.apps.reduce((n, a) => Math.max(n, a.copiedAt ?? 0), 0),
    stacks: device.apps.map((app) => ({ key: stackKey(device.id, app.package), device: device.id, app })),
  }))
}

export function filterStacks(stacks: readonly Stack[], query: string): Stack[] {
  const q = query.trim().toLowerCase()
  if (!q) return [...stacks]
  return stacks.filter(
    (s) =>
      appName(s.app).toLowerCase().includes(q) ||
      s.app.package.toLowerCase().includes(q) ||
      s.app.databases.some((d) => d.path.toLowerCase().includes(q)),
  )
}

export function baseName(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1)
}

export function fileLabels(dbs: readonly AppsDataDatabase[]): Map<string, string> {
  const counts = new Map<string, number>()
  for (const d of dbs) counts.set(baseName(d.path), (counts.get(baseName(d.path)) ?? 0) + 1)
  return new Map(dbs.map((d) => [d.path, (counts.get(baseName(d.path)) ?? 0) > 1 ? d.path : baseName(d.path)]))
}

export function devicePath(pkg: string, path: string): string {
  const slash = path.indexOf("/")
  const part = path.slice(0, slash)
  const rest = path.slice(slash + 1)
  return part === "user_de" ? `/data/user_de/0/${pkg}/${rest}` : `/data/data/${pkg}/${rest}`
}

export function downloadPath(device: string, pkg: string, db: string): string {
  return `/api/v1/apps-data/${encodeURIComponent(device)}/${encodeURIComponent(pkg)}/download?${new URLSearchParams({ db }).toString()}`
}

function looksJson(v: string): boolean {
  const s = v.trimStart()
  if (s[0] !== "{" && s[0] !== "[") return false
  try {
    const parsed: unknown = JSON.parse(v)
    return typeof parsed === "object" && parsed !== null
  } catch {
    return false
  }
}

export function refineColumns(cols: readonly DataColumn[], rows: readonly (readonly CellValue[])[]): DataColumn[] {
  return cols.map((c, i) => {
    const values = rows.map((r) => r[i]).filter((v) => v !== null && v !== undefined)
    if (values.length === 0) return c
    if ((c.type === "text" || c.type === "blob") && values.every((v) => typeof v === "string" && looksJson(v)))
      return { ...c, type: "json" }
    if (c.type === "time" && values.some((v) => typeof v === "number" && Math.abs(v) > 1e11))
      return { ...c, timeUnit: "ms" }
    return c
  })
}
