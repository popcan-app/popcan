import type { SharedLink, SharedLinkInput, SharedPage } from "../api/api.gen"
import { ApiError } from "../api/request"

export type LinkKind = SharedLinkInput["kind"]

/** How many days a link may be asked to work; 0 has no end. */
export const LIVES = [1, 7, 30, 0] as const

export interface LinkDraft {
  kind: LinkKind
  path: string
  days: number
}

const lifeOf = (kind: LinkKind): number => (kind === "secret" ? 7 : 0)

export const newLink = (page: SharedPage): LinkDraft => ({
  kind: "secret",
  path: goodPath(page.name) ? page.name : "",
  days: lifeOf("secret"),
})

/** Another kind starts with its own usual life. */
export const withKind = (d: LinkDraft, kind: LinkKind): LinkDraft =>
  kind === d.kind ? d : { ...d, kind, days: lifeOf(kind) }

export const goodPath = (path: string): boolean => /^[a-z0-9][a-z0-9-]{1,47}$/.test(path)

/** What to ask the server for, or undefined while the draft is not complete. */
export function linkInput(d: LinkDraft): SharedLinkInput | undefined {
  if (d.kind === "secret") return { kind: "secret", days: d.days }
  return goodPath(d.path) ? { kind: "readable", path: d.path, days: d.days } : undefined
}

export type ShareState = "private" | "public" | "noLink"

export function shareState(page: SharedPage): ShareState {
  if (!page.published) return "private"
  return page.links.some((l: SharedLink) => !l.ended) ? "public" : "noLink"
}

export function failedAs(e: unknown, code: "changed" | "taken" | "address"): boolean {
  if (!(e instanceof ApiError) || typeof e.body !== "object" || e.body === null) return false
  return "code" in e.body && e.body.code === code
}
