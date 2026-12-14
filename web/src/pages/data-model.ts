import type { CellValue, DataColumn, Status } from "@popcan/ui"
import type { AppsDataApp, AppsDataDatabase, AppsDataPhoneData } from "../api/api.gen"

export interface Stack {
  key: string
  user: number
  app: AppsDataApp
}

const packagePattern = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$/

export function stackKey(pkg: string, user = 0): string {
  return user > 0 ? `${pkg}@${user}` : pkg
}

export function userOf(location: string): number {
  const search = location.includes("?") ? location.slice(location.indexOf("?")) : ""
  const raw = new URLSearchParams(search).get("user")
  if (!raw || !/^\d{1,3}$/.test(raw)) return 0
  const n = Number(raw)
  return n >= 0 && n <= 999 ? n : 0
}

export function targetOf(location: string): string | undefined {
  const search = location.includes("?") ? location.slice(location.indexOf("?")) : ""
  const q = new URLSearchParams(search)
  const pkg = q.get("package") ?? ""
  if (pkg.length > 255 || !packagePattern.test(pkg)) return undefined
  return stackKey(pkg, userOf(location))
}

export function appsDataHref(pkg: string, user = 0): string {
  const q = new URLSearchParams({ package: pkg })
  if (user > 0) q.set("user", String(user))
  return `/apps-data?${q.toString()}`
}

export function appName(app: AppsDataApp): string {
  return app.label || app.package
}

export function phoneStatus(data: AppsDataPhoneData | undefined): Status {
  return data?.online ? "ok" : "off"
}

export function stacksOf(data: AppsDataPhoneData | undefined): Stack[] {
  const defaultUser = data?.user ?? 0
  return (data?.apps ?? []).map((app) => {
    const user = app.user ?? defaultUser
    return { key: stackKey(app.package, user), user, app }
  })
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

export function devicePath(pkg: string, path: string, user = 0): string {
  const slash = path.indexOf("/")
  const part = path.slice(0, slash)
  const rest = path.slice(slash + 1)
  if (part === "user_de") return `/data/user_de/${user}/${pkg}/${rest}`
  return user > 0 ? `/data/user/${user}/${pkg}/${rest}` : `/data/data/${pkg}/${rest}`
}

export function downloadUrl(pkg: string, db: string, user?: number): string {
  const q = new URLSearchParams({ db })
  if (user !== undefined && user > 0) q.set("user", String(user))
  return `/api/v1/apps-data/${encodeURIComponent(pkg)}/download?${q.toString()}`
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
