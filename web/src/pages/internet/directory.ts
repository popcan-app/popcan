import {
  deviceGet,
  devicesAppsList,
  devicesProfilesList,
  type Device,
  type DeviceAndroidProfile,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"

export interface AppEntry {
  pkg: string
  label: string
}

export interface Directory {
  device: Device | undefined
  profiles: DeviceAndroidProfile[]
  apps: AppEntry[]
  app: (pkg: string) => string
  profile: (user: number) => string
}

export function mergeApps(lists: readonly (readonly { package: string; label: string }[])[]): AppEntry[] {
  const byPkg = new Map<string, string>()
  for (const list of lists) for (const a of list) if (!byPkg.get(a.package)) byPkg.set(a.package, a.label || "")
  return [...byPkg]
    .map(([pkg, label]) => ({ pkg, label: label || pkg }))
    .toSorted((a, b) => a.label.localeCompare(b.label) || a.pkg.localeCompare(b.pkg))
}

export function useDirectory(): Directory {
  const device = useQuery("net:device", () => deviceGet(), 60_000)
  const connected = device.data?.connected === true
  const apps = useQuery(`net:apps:${connected}`, () =>
    connected
      ? devicesAppsList({}).then(
          (l) => mergeApps([l]),
          () => [],
        )
      : Promise.resolve([]),
  )
  const profilesQ = useQuery(`net:profiles:${connected}`, () =>
    connected ? devicesProfilesList().catch(() => []) : Promise.resolve([]),
  )
  const profiles = profilesQ.data ?? []
  const appNames = new Map((apps.data ?? []).map((a) => [a.pkg, a.label]))
  const profileNames = new Map(profiles.map((p) => [p.user, p.name]))
  const profile = (user: number) => {
    if (user === 0) return t("tasks.profile.main")
    return profileNames.get(user) || t("tasks.profile.item", { id: user })
  }
  const app = (target: string) => {
    const at = target.lastIndexOf("@")
    if (at > 0) {
      const pkg = target.slice(0, at)
      const user = Number(target.slice(at + 1))
      if (Number.isInteger(user) && user > 0) {
        return `${appNames.get(pkg) || pkg} (${profile(user)})`
      }
    }
    return appNames.get(target) || target
  }
  return {
    device: device.data,
    profiles,
    apps: apps.data ?? [],
    app,
    profile,
  }
}
