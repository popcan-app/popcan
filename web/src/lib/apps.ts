import type { DeviceApp, DevicePackage } from "../api/api.gen"

export type Kind = "user" | "sys" | "all"

export const KINDS: readonly (readonly [Kind, string])[] = [
  ["user", "apps.filter.installed"],
  ["sys", "apps.filter.system"],
]

export interface Entry {
  id: string
  device: string
  pkg: string
  name: string
  version: string
  system: boolean
  enabled: boolean
  launchable: boolean
}

export function entries(device: string, pkgs: readonly DevicePackage[], apps: readonly DeviceApp[]): Entry[] {
  const labels = new Map(apps.map((a) => [a.package, a]))
  return pkgs
    .map((p) => {
      const a = labels.get(p.package)
      return {
        id: `${device}:${p.package}`,
        device,
        pkg: p.package,
        name: a?.label || p.package,
        version: p.versionName ?? String(p.versionCode),
        system: p.system,
        enabled: p.enabled,
        launchable: a !== undefined,
      }
    })
    .toSorted((x, y) => x.name.localeCompare(y.name) || x.pkg.localeCompare(y.pkg))
}

export function matches(e: Entry, kind: Kind, query: string): boolean {
  if (kind === "user" && e.system) return false
  if (kind === "sys" && !e.system) return false
  const q = query.trim().toLowerCase()
  return q === "" || e.name.toLowerCase().includes(q) || e.pkg.toLowerCase().includes(q)
}
