import type { PhoneCalendars, SharedLink, SharedLinkInput, SharedPage } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { permissionsOf } from "./skills-model"

/** Whether visitors of a page can look for free times or book one. */
export const books = (page: SharedPage): boolean =>
  page.functions.some((f) => f.needs.some((n) => n === "calendar.free" || n === "calendar.book"))

/** Why visitors of a page see no free times. Days that are too full close only the pages that look at them. */
export function noTimesFor(page: SharedPage, phone: PhoneCalendars | undefined): PhoneCalendars["gap"] {
  if (!phone || !books(page)) return undefined
  return phone.crowded?.length && !phone.crowded.includes(`page:${page.name}`) ? undefined : phone.gap
}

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

const changeItems = (page: SharedPage, names: readonly string[]) =>
  names.map((name) =>
    page.functions.some((f) => f.name === name && f.sends)
      ? { id: `sends:${name}`, label: t("pages.shared.warning.sends", { name }) }
      : { id: `changes:${name}`, label: t("pages.shared.warning.changes", { name }) },
  )

const unaskedItems = (names: readonly string[]) =>
  names.map((name) => ({ id: `unasked:${name}`, label: t("pages.shared.warning.unasked", { name }) }))

/** What strangers can make the server do through a page: first what they could not do before, then the rest. */
export function pageRights(page: SharedPage) {
  const split = (all: readonly string[], fresh: readonly string[]) => {
    const now = [...new Set(all)].toSorted()
    const isNew = (x: string) => !page.published || fresh.includes(x)
    return { added: now.filter(isNew), removed: [], unchanged: now.filter((x) => !isNew(x)) }
  }
  const rights = permissionsOf(
    split(
      page.functions.flatMap((f) => f.needs),
      page.newNeeds,
    ),
    split(
      page.functions.flatMap((f) => f.hosts),
      page.newHosts,
    ),
  )
  const changes = split(
    page.functions.filter((f) => f.mutates).map((f) => f.name),
    page.newMutates,
  )
  const unasked = split(page.unasked, page.newUnasked)
  return {
    added: [...rights.added, ...changeItems(page, changes.added), ...unaskedItems(unasked.added)],
    removed: rights.removed,
    unchanged: [...rights.unchanged, ...changeItems(page, changes.unchanged), ...unaskedItems(unasked.unchanged)],
  }
}

export function failedAs(e: unknown, code: "changed" | "taken" | "address" | "preview"): boolean {
  if (!(e instanceof ApiError) || typeof e.body !== "object" || e.body === null) return false
  return "code" in e.body && e.body.code === code
}
