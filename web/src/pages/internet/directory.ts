import { devicesAppsList, devicesList, type Device } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"

export interface AppEntry {
  pkg: string
  label: string
}

export interface Directory {
  devices: Device[]
  apps: AppEntry[]
  device: (id: string) => string
  app: (pkg: string) => string
}

export function mergeApps(lists: readonly (readonly { package: string; label: string }[])[]): AppEntry[] {
  const byPkg = new Map<string, string>()
  for (const list of lists) for (const a of list) if (!byPkg.get(a.package)) byPkg.set(a.package, a.label || "")
  return [...byPkg]
    .map(([pkg, label]) => ({ pkg, label: label || pkg }))
    .toSorted((a, b) => a.label.localeCompare(b.label) || a.pkg.localeCompare(b.pkg))
}

export function useDirectory(): Directory {
  const devices = useQuery("net:devices", () => devicesList(), 60_000)
  const list = devices.data ?? []
  const connected = list.filter((d) => d.connected)
  const apps = useQuery(`net:apps:${connected.map((d) => d.id).join(",")}`, () =>
    Promise.all(connected.map((d) => devicesAppsList({ id: d.id }).catch(() => []))).then(mergeApps),
  )
  const deviceNames = new Map(list.map((d) => [d.id, d.name]))
  const appNames = new Map((apps.data ?? []).map((a) => [a.pkg, a.label]))
  return {
    devices: list,
    apps: apps.data ?? [],
    device: (id) => deviceNames.get(id) || id,
    app: (pkg) => appNames.get(pkg) || pkg,
  }
}
