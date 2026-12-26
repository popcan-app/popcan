export const PHONE_PAGES = [
  "android",
  "camera",
  "copies",
  "logs",
  "move",
  "new-apps",
  "notifications",
  "profiles",
  "screen",
  "server",
  "services",
  "space",
] as const
export type PhonePart = "main" | (typeof PHONE_PAGES)[number]

export interface PhoneView {
  part: PhonePart
  /** The screen to show; the owner's own one without it */
  display?: number
}

export const PHONE_PATH = "/phone"
const DISPLAY = /^\d{1,7}$/

export function phoneViewOf(location: string): PhoneView {
  const [path = "", search = ""] = location.split("?")
  const asked = new URLSearchParams(search).get("display") ?? ""
  const rest = path.replace(/\/+$/, "").slice(PHONE_PATH.length + 1)
  return {
    part: PHONE_PAGES.find((p) => p === rest) ?? "main",
    display: DISPLAY.test(asked) ? Number(asked) : undefined,
  }
}

export function phonePath(part: PhonePart = "main", display?: number): string {
  const base = part === "main" ? PHONE_PATH : `${PHONE_PATH}/${part}`
  return display === undefined ? base : `${base}?display=${display}`
}
