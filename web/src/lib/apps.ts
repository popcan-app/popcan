import type { MessageKey } from "../i18n"
import type { DeviceApp, DevicePackage } from "../api/api.gen"

export type Kind = "user" | "sys" | "run" | "all"

export const KINDS: readonly (readonly [Kind, MessageKey])[] = [
  ["user", "apps.filter.installed"],
  ["sys", "apps.filter.system"],
  ["run", "apps.filter.running"],
]

export interface Entry {
  id: string
  pkg: string
  name: string
  version: string
  system: boolean
  enabled: boolean
  launchable: boolean
  running: boolean
}

export function entries(
  pkgs: readonly DevicePackage[],
  apps: readonly DeviceApp[],
  running: ReadonlySet<string> = new Set(),
): Entry[] {
  const labels = new Map(apps.map((a) => [a.package, a]))
  return pkgs
    .map((p) => {
      const a = labels.get(p.package)
      return {
        id: p.package,
        pkg: p.package,
        name: a?.label || p.package,
        version: p.versionName ?? String(p.versionCode),
        system: p.system,
        enabled: p.enabled,
        launchable: a !== undefined,
        running: a?.running === true || running.has(p.package),
      }
    })
    .toSorted((x, y) => x.name.localeCompare(y.name) || x.pkg.localeCompare(y.pkg))
}

export function matches(e: Entry, kind: Kind, query: string): boolean {
  if (kind === "user" && e.system) return false
  if (kind === "sys" && !e.system) return false
  if (kind === "run" && !e.running) return false
  const q = query.trim().toLowerCase()
  return q === "" || e.name.toLowerCase().includes(q) || e.pkg.toLowerCase().includes(q)
}

export function runningPackages(procs: readonly { packages: readonly string[] | null }[]): Set<string> {
  return new Set(procs.flatMap((p) => p.packages ?? []))
}
