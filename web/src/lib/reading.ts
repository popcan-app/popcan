import { settingsList, settingsPut } from "../api/api.gen"

export const KEPT = "a11y.excludePackages"

/** The apps nobody reads, as the setting keeps them. */
export function keptApps(value: string): string[] {
  return [
    ...new Set(
      value
        .split(",")
        .map((p) => p.trim())
        .filter(Boolean),
    ),
  ]
}

export function withKept(value: string, pkg: string, kept: boolean): string {
  const rest = keptApps(value).filter((p) => p !== pkg)
  return (kept ? [...rest, pkg] : rest).join(",")
}

/** Changes one app of the list as it is on the server now, so that a page left open takes no other app off it. */
export async function keepApp(pkg: string, kept: boolean): Promise<void> {
  const now = (await settingsList()).find((s) => s.key === KEPT)
  if (!now) throw new Error("settings")
  await settingsPut({ key: KEPT }, { value: withKept(now.value ?? "", pkg, kept) })
}
