import type {
  StashActor,
  StashAlike,
  StashChange,
  StashEarlier,
  StashEdit,
  StashEntry,
  StashInput,
  StashPasskey,
  StashPersona,
  StashPersonaAddress,
  StashPersonaItem,
  StashSecret,
  StashSummary,
  StashUse,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { locale as shown, t, type MessageKey } from "../../i18n"
import { clock, dayOf, shortDate } from "../../lib/format"

export type Kind = StashSummary["kind"]
export type Access = StashSummary["access"]
export const KINDS = ["login", "card", "persona", "key", "note"] as const satisfies readonly Kind[]

export const KIND_NAMES: Record<Kind, MessageKey> = {
  login: "stash.kind.login",
  card: "stash.kind.card",
  persona: "stash.kind.persona",
  key: "stash.kind.key",
  note: "stash.kind.note",
}

export const ACCESS_NAMES: Record<Access, MessageKey> = {
  me: "stash.access.me",
  ask: "stash.access.ask",
  all: "stash.access.all",
}

export function atText(at: number, now: number): string {
  const day = dayOf(at, now)
  return day === "earlier"
    ? shortDate(at)
    : t(day === "today" ? "stash.at.today" : "stash.at.yesterday", { time: clock(at) })
}

export function whoText(a: StashActor): string {
  const name = a.name ?? ""
  switch (a.kind) {
    case "you":
      return t("stash.who.you")
    case "agent":
      return name || t("stash.who.agent")
    case "mcp":
      return name || t("stash.who.program")
    case "skill":
      return name ? t("stash.who.skill", { name }) : t("stash.who.aSkill")
    default:
      return name || t("stash.who.task")
  }
}

const USED: Record<NonNullable<StashUse["used"]>[number], MessageKey> = {
  login: "stash.used.login",
  password: "stash.used.password",
  code: "stash.used.code",
  passkey: "stash.used.passkey",
  value: "stash.used.value",
  field: "stash.used.field",
  persona: "stash.used.persona",
}

const NOT_FILLED = "Not filled in by autofill"

const SUMMARIES: Readonly<Record<string, MessageKey>> = {
  Created: "stash.done.created",
  Imported: "stash.done.imported",
  Edited: "stash.done.edited",
  "Value changed": "stash.done.value",
  "Passkey added": "stash.done.passkey",
  Exported: "stash.done.exported",
  Deleted: "stash.done.deleted",
  Restored: "stash.done.restored",
  Duplicated: "stash.done.duplicated",
  "Earlier value shown": "stash.done.earlierShown",
  "Earlier value brought back": "stash.done.earlierBack",
  "Earlier value deleted": "stash.done.earlierGone",
}

function usedText(used: NonNullable<StashUse["used"]>): string {
  const words = used.map((part, i) => (i ? t(USED[part]).toLocaleLowerCase(shown) : t(USED[part])))
  return new Intl.ListFormat(shown, { type: "conjunction" }).format(words)
}

/** What a line of the history says. What was used and where comes from the server's own fields, older lines have only its words. */
export function changeText(c: StashChange, appName: (app: string) => string): string {
  if (c.change === "read" && c.used?.length) {
    const what = usedText(c.used)
    if (c.app) return t("stash.done.usedIn", { what, place: appName(c.app) })
    if (c.site) return t("stash.done.usedOn", { what, place: c.site })
    return t("stash.done.used", { what })
  }
  if (c.change === "give" && c.used?.length) {
    const words = { what: usedText(c.used), place: appName(c.app ?? "") }
    return c.summary === NOT_FILLED ? t("stash.done.notFilled", words) : t("stash.done.sent", words)
  }
  if (c.change === "reveal" && c.used?.length) return t("stash.done.shown")
  const known = Object.hasOwn(SUMMARIES, c.summary) ? SUMMARIES[c.summary] : undefined
  return known ? t(known) : c.summary
}

export function useText(use: StashUse | undefined, now: number): string {
  return use ? t("stash.used.last", { when: atText(use.at, now), who: whoText(use.by) }) : t("stash.used.never")
}

export function daysLeft(goneAt: number, now: number): number {
  return Math.max(0, Math.ceil((goneAt - now / 1000) / 86_400))
}

/** What stands under the name of an item in a list. */
export function detailOf(
  e: Pick<StashSummary, "kind" | "username" | "email" | "password" | "code" | "passkeys">,
): string {
  if (e.kind !== "login") return t(KIND_NAMES[e.kind])
  if (e.username || e.email) return e.username || e.email || ""
  if (e.passkeys > 0) return t("stash.kind.passkey")
  return t(e.password || e.code ? "stash.kind.login" : "stash.list.unfinished")
}

export const listed = (names: readonly string[]): string =>
  names.length < 2
    ? (names[0] ?? "")
    : t("stash.names.and", { first: names.slice(0, -1).join(", "), last: names.at(-1) ?? "" })

/** Which of the two rules the joined login gets: the one that lets in fewer. */
export const stricter = (a: Access, b: Access): Access =>
  a === "me" || b === "me" ? "me" : a === "ask" || b === "ask" ? "ask" : "all"

export const CANNOT: Record<NonNullable<StashAlike["cannot"]>, MessageKey> = {
  "too-many-passkeys": "stash.join.cannot.passkeys",
  "too-many-sites": "stash.join.cannot.sites",
  "too-many-apps": "stash.join.cannot.apps",
}

export function cannotOf(code: unknown): NonNullable<StashAlike["cannot"]> | undefined {
  return typeof code === "string" && Object.hasOwn(CANNOT, code)
    ? (code as NonNullable<StashAlike["cannot"]>)
    : undefined
}

/** A change of an entry in full, made to the version it was read at */
export function editOf(e: StashEntry, change: Partial<StashInput>): StashEdit {
  return {
    kind: e.kind,
    name: e.name,
    slug: e.slug,
    username: e.username,
    email: e.email,
    access: e.access,
    note: e.note,
    meta: e.meta,
    sites: e.sites,
    apps: e.apps,
    ...change,
    version: e.version,
  }
}

export function isStale(e: unknown): boolean {
  return e instanceof ApiError && e.status === 412
}

export function formatBirthday(iso: string, locale: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso)
  if (!m) return iso
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])))
  return Number.isNaN(d.getTime())
    ? iso
    : new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(d)
}

export const addressText = (a: StashPersonaAddress): string =>
  [a.street, [a.postalCode, a.city].filter(Boolean).join(" "), a.region, a.country].filter(Boolean).join(", ")

export const emptyAddress = (a: StashPersonaAddress): boolean =>
  !a.street && !a.city && !a.region && !a.postalCode && !a.country

export const PERSONA_LISTS = ["emails", "phones", "pickups", "extra"] as const
export type PersonaList = (typeof PERSONA_LISTS)[number]

export const PERSONA_NAMES: Record<PersonaList | "addresses" | "birthday", MessageKey> = {
  emails: "stash.persona.email",
  phones: "stash.persona.phone",
  addresses: "stash.persona.address",
  pickups: "stash.persona.pickup",
  extra: "stash.persona.other",
  birthday: "stash.persona.birthday",
}

export const emptyPersona = (): StashPersona => ({
  name: "",
  emails: [],
  phones: [],
  addresses: [],
  extra: [],
  pickups: [],
})

export interface PersonaLine {
  id: string
  label: string
  value: string
  hidden: boolean
  preferred: boolean
}

const plain = (id: string, label: string, value: string, hidden = false) => ({
  id,
  label,
  value,
  hidden,
  preferred: false,
})

/** The lines of a persona. A hidden value is blank until the owner asked for it. */
export function personaLines(p: StashPersona, locale: string): PersonaLine[] {
  const of = (list: PersonaList) =>
    p[list].map((x: StashPersonaItem) => ({
      id: x.id,
      label: x.label || t(PERSONA_NAMES[list]),
      value: x.value,
      hidden: x.sensitive === true,
      preferred: list === "pickups" && p.preferred === x.id,
    }))
  const key = (list: string, lines: PersonaLine[]) => lines.map((l) => ({ ...l, id: `${list}:${l.id}` }))
  return [
    ...(p.name ? [plain("name", t("stash.persona.name"), p.name)] : []),
    ...key("emails", of("emails")),
    ...key("phones", of("phones")),
    ...p.addresses.map((a) =>
      plain(`addresses:${a.id}`, a.label || t(PERSONA_NAMES.addresses), addressText(a), a.sensitive === true),
    ),
    ...key("pickups", of("pickups")),
    ...(p.birthday || p.birthdaySensitive
      ? [
          plain(
            "birthday",
            t(PERSONA_NAMES.birthday),
            p.birthday ? formatBirthday(p.birthday, locale) : "",
            p.birthdaySensitive === true,
          ),
        ]
      : []),
    ...key("extra", of("extra")),
  ]
}

interface EarlierLine {
  id: string
  label: string
  /** A text of several lines */
  long?: boolean
  pick: (secret: StashSecret) => string
}

const VALUE_NAMES: Record<Kind, MessageKey> = {
  login: "stash.field.password",
  card: "stash.card.number",
  persona: "stash.kind.persona",
  key: "stash.field.key",
  note: "stash.field.text",
}

/** What one change replaced in an item, a line for each value. */
export function earlierLines(kind: Kind, earlier: StashEarlier): EarlierLine[] {
  return earlier.parts.flatMap((part): EarlierLine[] => {
    switch (part) {
      case "code":
        return [{ id: part, label: t("stash.form.seed"), pick: (s) => s.seed ?? "" }]
      case "cvc":
        return [{ id: part, label: t("stash.card.cvc"), pick: (s) => s.cvc ?? "" }]
      case "field":
        return (earlier.fields ?? []).map((label, i) => ({
          id: `field:${i}`,
          label,
          pick: (s) => s.fields?.[i]?.value ?? "",
        }))
      case "persona":
        return [
          {
            id: part,
            label: t("stash.kind.persona"),
            long: true,
            pick: (s) =>
              (s.persona ? personaLines(s.persona, shown).map((l) => `${l.label}: ${l.value}`) : []).join("\n"),
          },
        ]
      default:
        return [{ id: part, label: t(VALUE_NAMES[kind]), long: kind === "note", pick: (s) => s.value }]
    }
  })
}

const idsOf = (p: StashPersona): string[] =>
  [p.emails, p.phones, p.addresses, p.extra, p.pickups].flat().map((x) => x.id)

/** An id no detail has, nor had when it was saved: the server puts a hidden value back by its id. */
export function nextItemId(p: StashPersona, saved?: StashPersona): string {
  const used = new Set([...idsOf(p), ...(saved ? idsOf(saved) : [])])
  let n = used.size + 1
  while (used.has(`n${n}`)) n++
  return `n${n}`
}

const LETTERS = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789-_.!"

/** A password of 20 signs from the browser's own source of chance, without signs that look alike. */
export function strongPassword(random = (n: number) => crypto.getRandomValues(new Uint32Array(n))): string {
  const limit = 2 ** 32 - (2 ** 32 % LETTERS.length)
  let out = ""
  while (out.length < 20)
    for (const n of random(32)) if (n < limit && out.length < 20) out += LETTERS[n % LETTERS.length]
  return out
}

export function passkeyText(p: Pick<StashPasskey, "createdAt" | "lastUsed">, now: number): string {
  const saved =
    p.createdAt > 0 ? t("stash.passkey.saved", { when: atText(p.createdAt, now) }) : t("stash.passkey.savedOnce")
  return p.lastUsed
    ? t("stash.passkey.usedLast", { saved, when: atText(Math.floor(p.lastUsed / 1000), now) })
    : t("stash.passkey.notUsed", { saved })
}

/** Whether a card number passes the check every card number carries. The server refuses one that does not. */
export function cardNumberOk(text: string): boolean {
  const digits = text.replace(/[\s-]/g, "")
  if (!/^\d{12,19}$/.test(digits)) return false
  let sum = 0
  for (let i = 0; i < digits.length; i++) {
    const n = Number(digits[digits.length - 1 - i]) * (i % 2 === 1 ? 2 : 1)
    sum += n > 9 ? n - 9 : n
  }
  return sum % 10 === 0
}
