import type { ModelConnection, ModelRole, UsageAdvice } from "../api/api.gen"
import { locale, t } from "../i18n"
import { money } from "./usage-model"

export type AdviceFor = UsageAdvice["for"]

const WORK: readonly AdviceFor[] = ["quick", "everyday", "hard"]

const ROLE_FOR: Readonly<Record<ModelRole["role"], readonly AdviceFor[]>> = {
  agent: ["everyday", "hard"],
  fast: ["quick"],
  vision: ["everyday", "quick"],
  image: ["pictures"],
  stt: ["listen"],
  tts: ["speak"],
  embedding: [],
}

/** What popcan.app advises for one connection, in the order it is shown. */
export function adviceFor(
  all: readonly UsageAdvice[],
  provider: string | undefined,
  role?: ModelRole["role"],
): UsageAdvice[] {
  const wanted = role ? ROLE_FOR[role] : WORK
  return wanted.flatMap((kind) => all.filter((a) => a.connection === provider && a.for === kind))
}

export const connected = (all: readonly UsageAdvice[], list: readonly ModelConnection[]): UsageAdvice[] => {
  const providers = new Set(list.map((c) => c.provider))
  return all.filter((a) => providers.has(a.connection))
}

const day = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" })

export function dateText(date: string): string {
  const at = Date.parse(`${date}T00:00:00Z`)
  return Number.isFinite(at) ? day.format(at) : date
}

export const checkedText = (a: UsageAdvice): string =>
  t(a.old ? "usage.advice.old" : "usage.advice.checked", { date: dateText(a.checkedOn) })

export const costText = (a: UsageAdvice): string | undefined =>
  a.cost === undefined ? undefined : t(a.plan ? "usage.advice.worth" : "usage.advice.cost", { cost: money(a.cost) })
