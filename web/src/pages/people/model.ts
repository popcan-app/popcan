import type { Person, PersonAccount, ServerApp } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { shortDate } from "../../lib/format"
import type { Settings } from "../../lib/settings"
import { saidWhen } from "../settings/said"

export const peopleOn = (s: Settings): boolean => s.get("serverapps.enabled") === "true"

export const listed = (names: readonly string[]): string =>
  new Intl.ListFormat(locale, { type: "conjunction" }).format(names)

/** Only what has a page can be opened by somebody. */
export const openable = (apps: readonly ServerApp[]): ServerApp[] =>
  apps.filter((a) => a.page && a.state !== "removed" && a.state !== "draft")

export type PersonState = "invited" | "ended" | "here"

export function stateOf(p: Person, nowMs: number): PersonState {
  if (p.passkeys > 0) return "here"
  return p.invited * 1000 > nowMs ? "invited" : "ended"
}

export function stateLine(p: Person, nowMs: number): string {
  const state = stateOf(p, nowMs)
  return state === "here"
    ? t("people.state.here", { since: shortDate(p.since), last: saidWhen(p.lastSeen || p.since, nowMs) })
    : t(`people.state.${state}`)
}

export function mayLine(p: Person, apps: readonly ServerApp[]): string {
  const titles = apps.filter((a) => p.apps.includes(a.id)).map((a) => a.title)
  return titles.length > 0 ? t("people.state.may", { apps: listed(titles) }) : t("people.state.mayNone")
}

export function whoMay(app: string, people: readonly Person[]): string {
  const names = people.filter((p) => p.apps.includes(app)).map((p) => p.name)
  if (names.length === 0) return t("people.apps.onlyYou")
  if (names.length === 1) return t("people.apps.youAnd", { name: names[0] ?? "" })
  return t("people.apps.who", { names: listed(names) })
}

export type AccountState = PersonAccount["state"]

export const accountOf = (p: Person, app: string): AccountState | undefined =>
  p.accounts.find((a) => a.app === app)?.state

/** Why somebody who may open an app does not get in as the others do. */
export function loginTrouble(state: AccountState | undefined, name: string): string | undefined {
  if (state === "apart") return t("people.login.apart", { name })
  if (state === "taken") return t("people.login.taken", { name })
  return undefined
}

/** What the owner has to know before letting somebody into an app that has accounts. */
export function lettingIn(app: ServerApp): string | undefined {
  const said = [
    app.ownAccounts ? t("people.app.ownAccounts") : undefined,
    app.allShared ? t("people.app.allShared") : undefined,
  ].filter((s) => s !== undefined)
  return said.length > 0 ? said.join(" ") : undefined
}

export const withApp = (p: Person, app: string, on: boolean): string[] =>
  on ? [...new Set([...p.apps, app])] : p.apps.filter((a) => a !== app)

const here = () => window.location.origin

/** Where the links of invitations lead. */
export const panelOrigin = (s: Settings): string => {
  const set = s.get("server.origin")
  return URL.canParse(set) ? new URL(set).origin : here()
}

export const invitationLink = (origin: string, token: string): string => `${origin}/invite#${token}`

/** Browsers make passkeys only for a name on an https address, or on the computer itself. */
export function takesPasskeys(origin: string): boolean {
  const { protocol, hostname } = new URL(origin)
  return hostname === "localhost" || (protocol === "https:" && !/^[\d.]+$|^\[/.test(hostname))
}

export const goodEmail = (text: string): boolean => text === "" || /^[^\s@<>]+@[^\s@<>]+$/.test(text)
