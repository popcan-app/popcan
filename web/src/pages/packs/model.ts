import type {
  Can,
  CanLine,
  PackAuthor,
  PackChange,
  PackHeader,
  PackNote,
  PackRow,
  PackStep,
  PackView,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { has, locale, t, tIf } from "../../i18n"
import { attempt } from "../../lib/act"
import { listed } from "../machines/model"
import { needItem } from "../skills-model"

export const camel = (code: string) => code.replaceAll(/-([a-z])/g, (_, c: string) => c.toUpperCase())

const unknown = (e: unknown) => (e instanceof ApiError && e.status === 404 ? "not-found" : "")

/** The panel's words for what the server refuses. */
export const refusal = (e: unknown): string | undefined => tIf(`packs.error.${camel(codeOf(e) ?? unknown(e))}`)

/** Runs what a button asks for and says in plain words why it did not work. */
export const tried = (run: () => Promise<unknown>): Promise<boolean> =>
  attempt(() =>
    run().catch((e: unknown) => {
      const why = refusal(e)
      throw why === undefined ? e : new Error(why, { cause: e })
    }),
  )

export const authorNames = (authors: readonly PackAuthor[]): string =>
  listed(authors.map((a) => a.name || a.github || "").filter(Boolean))

const plain = (text: string) => text.normalize("NFD").replaceAll(/\p{M}/gu, "").toLowerCase()

export function findPacks(rows: readonly PackRow[], query: string): PackRow[] {
  const wanted = plain(query).split(/\s+/).filter(Boolean)
  return rows.filter(({ header: h }) => {
    const text = plain(
      [h.id, h.name, h.text, h.app?.package ?? "", ...(h.server?.words ?? []), ...(h.server?.replaces ?? [])].join(" "),
    )
    return wanted.every((w) => text.includes(w))
  })
}

export const isHere = (row: Pick<PackRow, "state">) => row.state !== "free"

export const ofServer = (row: Pick<PackRow, "header">) => row.header.server !== undefined

export function rowState(row: PackRow): string | undefined {
  if (row.state === "adding" || row.state === "failed" || row.state === "stopped") return t(`packs.state.${row.state}`)
  if (row.waiting) return t("packs.state.waiting", { version: row.waiting })
  if (row.fits) return fitsTitle(row.fits, row.header)
  return isHere(row) ? t("packs.state.added") : undefined
}

type Fits = NonNullable<PackRow["fits"]>

export const fitsTitle = (fits: Exclude<Fits, "">, header: PackHeader): string =>
  t(`packs.fits.${fits}`, { version: header.popcan })

export function fitsText(v: PackView): string {
  switch (v.fits || "refused") {
    case "broken":
      return t("packs.fits.brokenText", { why: v.header.broken?.why ?? "" })
    case "withdrawn":
      return v.withdrawn ? t("packs.fits.withdrawnText", { why: v.withdrawn.why }) : t("packs.fits.withdrawnNone")
    default:
      return t(`packs.fits.${(v.fits || "refused") as Exclude<Fits, "" | "broken" | "withdrawn">}Text`)
  }
}

/** The name of a function as words: skill#orderAgain is "order again". */
const workOf = (ref: string) =>
  (ref.split("#").at(-1) ?? ref).replaceAll(
    /([a-z0-9])([A-Z])/g,
    (_, a: string, b: string) => `${a} ${b.toLowerCase()}`,
  )

const PRIVATE = {
  codes: "packs.can.what.codes",
  mail: "packs.can.what.mail",
  sms: "packs.can.what.sms",
  calls: "packs.can.what.calls",
  notifications: "packs.can.what.notifications",
  wallet: "packs.can.what.wallet",
  "wallet.read": "packs.can.what.wallet",
  "files.read": "packs.can.what.files",
  "calendar.read": "packs.can.what.calendar",
} as const

type NameOf = (app: string) => string

const after = (text: string, prefix: string) => (text.startsWith(prefix) ? text.slice(prefix.length) : undefined)

function privateText(what: string, nameOf: NameOf): string {
  if (Object.hasOwn(PRIVATE, what)) return t(PRIVATE[what as keyof typeof PRIVATE])
  const otp = after(what, "stash.otp:")
  if (otp) return t("packs.can.what.otp", { name: otp })
  const data = after(what, "db:read:")
  if (data) return t("packs.can.what.data", { name: data })
  const app = after(what, "appdata:")
  return app ? t("packs.can.what.appdata", { name: nameOf(app) }) : what
}

function wayText(to: string): string {
  if (to === "mail.send") return t("packs.can.way.mail")
  if (to === "sms.send") return t("packs.can.way.sms")
  const mcp = after(to, "mcp:")
  return mcp ? t("packs.can.way.mcp", { name: mcp }) : to
}

function rightText(what: string): string {
  if (what === "signsIn") return t("packs.can.signsIn")
  if (what === "service") return t("packs.can.service")
  const { label } = needItem(what)
  return label === what && !what.includes(" ") ? t("packs.can.right", { what }) : label
}

/** One line of what the code of a pack can do. */
export function canText(l: CanLine, nameOf: NameOf): string {
  switch (l.kind) {
    case "pays":
    case "sends":
    case "deletes":
      return t(`packs.can.${l.kind}`, { what: workOf(l.what) })
    case "pair":
      return t("packs.can.pair", { what: privateText(l.what, nameOf), where: wayText(l.to ?? "") })
    case "app":
      return t("packs.can.app", { what: nameOf(l.what) })
    case "slot":
      return l.to ? t("packs.can.slotFor", { what: l.what, where: l.to }) : t("packs.can.slot", { what: l.what })
    case "hook":
      return t("packs.can.hook", { what: l.to || workOf(l.what) })
    case "right":
      return rightText(l.what)
    default:
      return t(`packs.can.${l.kind}`, { what: l.what })
  }
}

export const RISKY: ReadonlySet<CanLine["kind"]> = new Set(["pays", "sends", "deletes", "pair"])

/** The skills a pack brings. */
export const skillsOf = (can: Pick<Can, "functions">): string[] => [
  ...new Set(can.functions.flatMap((ref) => ref.split("#")[0] || [])),
]

function languageName(code: string): string {
  try {
    return new Intl.DisplayNames(locale, { type: "language" }).of(code) ?? code
  } catch {
    return code
  }
}

export { languageName }

export function noteText(n: PackNote): string {
  const { what = "", was = "" } = n
  switch (n.code) {
    case "tried-newer":
      return t("packs.tried.newer", { version: was, mine: what })
    case "language":
      return t("packs.tried.language", { language: languageName(was), mine: languageName(what) })
    case "authors":
      return t("packs.note.authors", { what, was })
    case "image":
      return t("packs.note.image", { what, was })
    case "override":
      return t("packs.note.override")
    case "away":
      return t("packs.note.away")
    case "last-step":
      return t("packs.note.lastStep")
    default:
      return t("packs.note.ownBroken", { what })
  }
}

export const fileName = (path: string) => path.split("/").at(-1) || path

export type Choice = "mine" | "new" | "joined"
export type Choices = Readonly<Record<string, Choice>>

export const conflictsOf = (v: Pick<PackView, "changes">): PackChange[] => (v.changes ?? []).filter((c) => c.conflict)

export const undecided = (v: Pick<PackView, "changes">): number => conflictsOf(v).filter((c) => !c.choice).length

export const conflictText = (c: PackChange, names: string): string =>
  t(`packs.changes.why.${camel(c.why || "both") as "both"}`, { file: fileName(c.path), name: names })

/** What the step says while it waits for the owner or after it failed. */
export function stepWhy(s: PackStep): string | undefined {
  if (s.state !== "asks" && s.state !== "failed") return undefined
  const code = s.name === "server" && s.state === "asks" ? "serverAsks" : camel(s.code ?? "")
  const key = `packs.steps.why.${code}`
  return has(key) ? t(key) : t("packs.steps.why.other")
}

const SKIPPED: ReadonlySet<PackStep["name"]> = new Set(["keys", "signin", "first"])

export const canSkip = (s: PackStep) => SKIPPED.has(s.name)

/** The version on the card is the one that is here, even while a last step waits for the owner. */
export const isSettled = (v: PackView): boolean =>
  v.installed !== undefined && ((v.steps ?? []).length === 0 || v.installed === v.header.version)

export const isGoing = (v: Pick<PackView, "state" | "steps">): boolean =>
  v.state === "adding" && !(v.steps ?? []).some((s) => s.state === "asks")
