import type { AppOverview } from "../api/api.gen"
import { appPath } from "./apps-model"

export const PHONE_PAGES = [
  "screen",
  "copies",
  "space",
  "profiles",
  "new-apps",
  "notifications",
  "services",
  "logs",
] as const
export type PhonePart = "main" | (typeof PHONE_PAGES)[number]

export type PhoneView = { kind: "display"; display: number } | { kind: "part"; part: PhonePart; display?: number }

export const PHONE_PATH = "/phone"
const DISPLAY = /^\d{1,7}$/

export function phoneViewOf(location: string): PhoneView {
  const [path = "", search = ""] = location.split("?")
  const asked = new URLSearchParams(search).get("display") ?? ""
  const display = DISPLAY.test(asked) ? Number(asked) : undefined
  const rest = path.replace(/\/+$/, "").slice(PHONE_PATH.length + 1)
  if (rest === "" && display !== undefined) return { kind: "display", display }
  return { kind: "part", part: PHONE_PAGES.find((p) => p === rest) ?? "main", display }
}

export function phonePath(part: PhonePart = "main", display?: number): string {
  const base = part === "main" ? PHONE_PATH : `${PHONE_PATH}/${part}`
  return display === undefined ? base : `${base}?display=${display}`
}

/** Where to look at a display: the app somebody uses on it, or the whole phone. */
export function displayPath(overview: Pick<AppOverview, "apps">, display: number): string {
  const row = overview.apps.find((a) => a.use?.display === display)
  return row ? appPath(row.app) : phonePath("screen", display)
}
