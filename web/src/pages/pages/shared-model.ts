import type { PhoneCalendars, SharedLink, SharedLinkInput, SharedPage, SharedPages } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { dayTime } from "../../lib/day-time"

export const SHARED_PATH = "/shared-pages"

export const sharedPath = (name: string, part?: "share" | "review"): string =>
  `${SHARED_PATH}/${encodeURIComponent(name)}${part ? `/${part}` : ""}`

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

const withoutScheme = (url: string): string => url.replace(/^https?:\/\//, "")

/** An address as people read it, without https:// and the slash at its end. */
export const shownUrl = (url: string): string => withoutScheme(url).replace(/\/$/, "")

const pathOf = (link: SharedLink): string | undefined => link.url?.split("/").findLast(Boolean)

/** The names readable links have now. Only the server knows whether a name is really free. */
export const takenNames = (pages: readonly SharedPage[]): readonly string[] =>
  pages.flatMap((p) => p.links.flatMap((l) => (l.kind === "readable" && !l.ended ? (pathOf(l) ?? []) : [])))

function freeName(name: string, taken: readonly string[]): string {
  let free = name
  for (let n = 2; taken.includes(free); n++) free = `${name.slice(0, 44)}-${n}`
  return free
}

export const newLink = (page: Pick<SharedPage, "name">, taken: readonly string[] = []): LinkDraft => ({
  kind: "secret",
  path: goodPath(page.name) ? freeName(page.name, taken) : "",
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

export const liveLinks = (page: Pick<SharedPage, "links">): SharedLink[] => page.links.filter((l) => !l.ended)

export function shareState(page: SharedPage): ShareState {
  if (!page.published) return "private"
  return liveLinks(page).length > 0 ? "public" : "noLink"
}

/** What waits for the owner. A page that is private waits for nothing. */
export const waitingOf = (page: SharedPage): SharedPage["waiting"] => (page.published ? page.waiting : undefined)

export const waitingCount = (pages: readonly SharedPage[]): number => pages.filter(waitingOf).length

export function linkWords(page: SharedPage, now: number): string {
  const live = liveLinks(page)
  const [one] = live
  if (live.length > 1) return t("pages.shared.links.some", { count: live.length })
  if (!one) {
    const last = Math.max(0, ...page.links.map((l) => l.expires ?? 0))
    return last > 0 ? t("pages.shared.links.ended", { time: dayTime(last, now) }) : ""
  }
  const kind = t(`pages.shared.link.${one.kind}`)
  return one.expires
    ? t("pages.shared.link.untilShort", { kind, time: dayTime(one.expires, now) })
    : t("pages.shared.link.endlessShort", { kind })
}

export interface Right {
  id: string
  label: string
  detail?: string
  hosts?: readonly string[]
}

const joined = (names: readonly string[]): string => names.join(", ")

interface Wanted {
  needs: ReadonlySet<string>
  hosts: readonly string[]
  unasked: readonly string[]
}

function rights(page: SharedPage, { needs, hosts, unasked }: Wanted): Right[] {
  const keeps = needs.has("db") || needs.has("kv")
  const writes = page.functions.some((f) => f.mutates && !f.sends && (f.needs.includes("db") || f.needs.includes("kv")))
  const known = new Set([
    "db",
    "kv",
    "calendar.free",
    "calendar.book",
    "mail.send",
    "sms.send",
    "net",
    "ai",
    "notify",
    "image",
  ])
  const out: (Right | false)[] = [
    keeps && {
      id: "data",
      label: t(writes ? "pages.shared.right.keep" : "pages.shared.right.read"),
      detail: t("pages.shared.right.dataAbout"),
    },
    needs.has("calendar.free") && {
      id: "free",
      label: t("pages.shared.right.free"),
      detail: t("pages.shared.right.freeAbout"),
    },
    unasked.length > 0
      ? {
          id: "unasked",
          label: t("pages.shared.right.unasked"),
          detail: t("pages.shared.right.unaskedAbout", { names: joined(unasked) }),
        }
      : needs.has("calendar.book") && {
          id: "book",
          label: t("pages.shared.right.book"),
          detail: t("pages.shared.right.bookAbout"),
        },
    needs.has("mail.send") && {
      id: "mail",
      label: t("pages.shared.right.mail"),
      detail: t("pages.shared.right.mailAbout"),
    },
    needs.has("sms.send") && {
      id: "sms",
      label: t("pages.shared.right.sms"),
      detail: t("pages.shared.right.smsAbout"),
    },
    (needs.has("net") || hosts.length > 0) && {
      id: "sites",
      label: t("pages.shared.right.sites"),
      detail: t("pages.shared.right.sitesAbout"),
      hosts,
    },
    needs.has("ai") && {
      id: "model",
      label: t("pages.shared.right.model"),
      detail: t("pages.shared.right.modelAbout"),
    },
    needs.has("notify") && {
      id: "notify",
      label: t("pages.shared.right.notify"),
      detail: t("pages.shared.right.notifyAbout"),
    },
    needs.has("image") && { id: "image", label: t("pages.shared.right.image") },
    ...[...needs].filter((n) => !known.has(n)).map((n) => ({ id: n, label: n })),
  ]
  return out.filter((r) => r !== false)
}

const union = (all: readonly string[]): string[] => [...new Set(all)].toSorted()

/** What strangers can make the server do through the version in the workspace, in words. */
export const rightsOf = (page: SharedPage): Right[] =>
  rights(page, {
    needs: new Set(page.functions.flatMap((f) => f.needs)),
    hosts: union(page.functions.flatMap((f) => f.hosts)),
    unasked: page.unasked,
  })

/** What the waiting version wants beyond what the owner accepted. Never empty when it waits for more rights. */
export function wantedOf(page: SharedPage): Right[] {
  const out = rights(page, { needs: new Set(page.newNeeds), hosts: page.newHosts, unasked: page.newUnasked })
  const named = (id: "changes" | "starts", names: readonly string[]) =>
    names.length > 0 &&
    out.push({
      id,
      label: t(`pages.shared.right.${id}`),
      detail: t(`pages.shared.right.${id}About`, { names: joined(names) }),
    })
  named("changes", page.newMutates)
  named(
    "starts",
    page.newFunctions.filter((name) => !page.newMutates.includes(name)),
  )
  if (page.newSecret)
    out.push({ id: "secret", label: t("pages.shared.right.secret"), detail: t("pages.shared.right.secretAbout") })
  return out
}

/** What the owner accepted before, as far as the server still tells. */
export function acceptedOf(page: SharedPage): Right[] {
  return rights(page, {
    needs: new Set(page.functions.flatMap((f) => f.needs).filter((n) => !page.newNeeds.includes(n))),
    hosts: union(page.functions.flatMap((f) => f.hosts)).filter((h) => !page.newHosts.includes(h)),
    unasked: page.unasked.filter((n) => !page.newUnasked.includes(n)),
  })
}

export const namesOf = (all: readonly Right[]): string => joined(all.map((r) => r.label))

/** A tunnel hides the address of the server, so that part of the warning is not said for it. */
export function throughTunnel(address: SharedPages["address"], tunnel: { state: string; pages?: string } | undefined) {
  return (
    address !== undefined &&
    tunnel?.state === "connected" &&
    URL.canParse(address) &&
    new URL(address).hostname === tunnel.pages
  )
}

export function failedAs(e: unknown, code: "changed" | "taken" | "address" | "preview" | "waiting"): boolean {
  if (!(e instanceof ApiError) || typeof e.body !== "object" || e.body === null) return false
  return "code" in e.body && e.body.code === code
}
