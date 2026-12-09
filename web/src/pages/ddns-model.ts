import type { DDNSAddress, DDNSStatus } from "../api/api.gen"
import { ApiError } from "../api/request"
import type { MessageKey } from "../i18n"

export const DDNS_DOMAIN = "cans.page"
export const PROBE_PATH = "/.well-known/popcan/dns"

const ERRORS = ["address", "document", "failed", "frozen", "refused", "replay", "unreachable"] as const
const CERT_ERRORS = ["directory", "dns", "refused", "storage", "unreachable"] as const
const REASONS: Readonly<Record<string, MessageKey>> = {
  budget: "ddns.address.reason.budget",
  hold: "ddns.address.reason.hold",
  "lease-expired": "ddns.address.reason.leaseExpired",
  misconfigured: "ddns.address.reason.misconfigured",
  mode: "ddns.address.reason.mode",
  replaced: "ddns.address.reason.replaced",
  takedown: "ddns.address.reason.takedown",
  unreachable: "ddns.address.reason.unreachable",
  "wrong-answer": "ddns.address.reason.wrongAnswer",
}

function known<T extends string>(list: readonly T[], v: string | undefined): T | undefined {
  return list.find((x) => x === v)
}

export type Tone = "ok" | "wait" | "bad"

export function ddnsSummary(s: DDNSStatus): { key: MessageKey; tone: Tone } {
  if (!s.on) return { key: "ddns.status.off", tone: "wait" }
  if (!s.identity) return { key: "ddns.status.needsId", tone: "bad" }
  if (s.lastError === "busy") return { key: "ddns.status.busy", tone: "wait" }
  if (s.lastError) return { key: `ddns.status.error.${known(ERRORS, s.lastError) ?? "failed"}`, tone: "bad" }
  if (!s.name) return { key: "ddns.status.name", tone: "wait" }
  if (s.state === "held" || s.state === "parked") return { key: `ddns.status.${s.state}`, tone: "bad" }
  if (!s.certNotAfter)
    return s.certError ? { key: "ddns.status.certError", tone: "bad" } : { key: "ddns.status.certWait", tone: "wait" }
  if (s.listenFailed) return { key: "ddns.status.listen", tone: "bad" }
  if (s.mode !== "ddns") return { key: "ddns.status.cert", tone: "ok" }
  if (s.addresses.some((a) => a.state === "published")) return { key: "ddns.status.active", tone: "ok" }
  if (s.addresses.some((a) => a.reason && a.reason !== "budget")) return { key: "ddns.status.withdrawn", tone: "bad" }
  return { key: "ddns.status.checking", tone: "wait" }
}

export function addressKey(a: DDNSAddress): MessageKey {
  const reason = a.reason && Object.hasOwn(REASONS, a.reason) ? REASONS[a.reason] : undefined
  if (reason) return reason
  if (a.state === "published") return "ddns.address.published"
  return a.state === "withdrawn" ? "ddns.address.withdrawn" : "ddns.address.checking"
}

export function certErrorKey(code: string | undefined): MessageKey | undefined {
  return code ? `ddns.cert.error.${known(CERT_ERRORS, code) ?? "refused"}` : undefined
}

const HOST = /^[a-z0-9-]{3,63}\.cans\.page$/

export function panelAddress(s: DDNSStatus | undefined): string | undefined {
  return s?.on && s.host && s.certNotAfter && HOST.test(s.host) ? `https://${s.host}` : undefined
}

const NAME = /^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/
const VOUCHER = /^[A-Za-z0-9_-]{16,512}$/

export function claimReady(name: string, voucher: string): boolean {
  return NAME.test(name.trim().toLowerCase()) && VOUCHER.test(voucher.trim())
}

export function claimProblem(e: unknown): "input" | "busy" | "other" {
  if (!(e instanceof ApiError)) return "other"
  if (e.status === 422) return "input"
  return e.status === 503 ? "busy" : "other"
}
