import type { AgreementChoice, AgreementOverview, AgreementView } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t, type MessageKey } from "../i18n"
import { errorText } from "../lib/act"

type ServiceID = AgreementView["service"]

const NAMES: Record<ServiceID, MessageKey> = {
  microg: "agreements.service.google",
  store: "agreements.service.store",
}

export interface AgreementText {
  does: MessageKey
  sends: MessageKey
  note: MessageKey
  say: MessageKey
}

/** The words of every agreement by the id the server names. A changed meaning is a new id, never a new wording here. */
export const TEXTS: Readonly<Record<string, AgreementText>> = {
  microgV1: {
    does: "agreements.microgV1.does",
    sends: "agreements.microgV1.sends",
    note: "agreements.microgV1.note",
    say: "agreements.microgV1.say",
  },
  storeV1: {
    does: "agreements.storeV1.does",
    sends: "agreements.storeV1.sends",
    note: "agreements.storeV1.note",
    say: "agreements.storeV1.say",
  },
}

/** The consents this page has the words of. A changed meaning is a new id. */
export const CONSENTS = { apps: "appsV1", stash: "stashV1" } as const

export const nameOfService = (s: ServiceID): string => t(NAMES[s])

/** Undefined when this page is older than the server: nothing can be accepted without its words. */
export function textOf(v: Pick<AgreementView, "text">): AgreementText | undefined {
  return Object.hasOwn(TEXTS, v.text) ? TEXTS[v.text] : undefined
}

/** The services whose accepted agreement was replaced: off until the owner answers. One that was never answered belongs to the setup. */
export function changedServices(o: AgreementOverview): AgreementView[] {
  return o.services.filter((s) => s.pending && s.acceptedVersion !== undefined)
}

/** What the owner's word on one service is sent as. */
export const choiceOf = (v: Pick<AgreementView, "service" | "version">, on: boolean): AgreementChoice =>
  on ? { service: v.service, on: true, version: v.version } : { service: v.service, on: false }

/** This tab is older than the server, so it has to load again before the owner can answer. */
export const isStale = (list: readonly AgreementView[]): boolean => list.some((s) => !textOf(s))

/** Turning on needs the text first, unless its version in force is already accepted. */
export const mustRead = (v: AgreementView): boolean => v.acceptedVersion !== v.version

const STATES: Record<AgreementView["state"], MessageKey> = {
  on: "agreements.state.on",
  off: "agreements.state.off",
  waiting: "agreements.state.waiting",
  applying: "agreements.state.applying",
  "old-image": "agreements.state.oldImage",
  failed: "agreements.state.failed",
}

export function stateLine(v: AgreementView): string {
  if (v.state === "on" && v.app) return t("agreements.state.onVersion", { version: v.app })
  if (v.state === "failed" && v.code === "timeout") return t("agreements.state.timeout")
  return t(STATES[v.state])
}

export function decideError(e: unknown): string {
  if (e instanceof ApiError && e.status === 409) return t("agreements.error.changed")
  return e instanceof ApiError && e.status === 403 ? t("apps.error.right") : errorText(e)
}

/** The account that came while the sign-in was open. */
export function arrived(before: readonly string[], now: readonly string[]): string | undefined {
  return now.find((a) => !before.includes(a))
}
