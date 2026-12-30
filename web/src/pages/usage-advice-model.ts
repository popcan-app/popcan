import type { ModelConnection, ModelRole, UsageAdvice, UsageModel, UsageRates, UsageRow } from "../api/api.gen"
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

export const findModel = (models: readonly UsageModel[], name: string | undefined): UsageModel | undefined =>
  name ? models.find((m) => m.model === name || m.aliases.includes(name)) : undefined

type Used = Pick<UsageRow, "input" | "output" | "cached" | "written">

const PER = 1_000_000

/** What tokens cost by a price, in micro-dollars. A cache price that is not known is the price of input. */
export function worthOf(used: Used, rates: UsageRates): number {
  return (
    (used.input * rates.input +
      used.output * rates.output +
      used.cached * (rates.cacheRead ?? rates.input) +
      used.written * (rates.cacheWrite ?? rates.input)) /
    PER
  )
}

export const DEAR = 1_000_000
const CHEAPER = 0.5

export interface DearChat {
  plan: boolean
  spent: number
  model: string
  percent: number
}

/** Whether a chat cost so much that a quick model would have been clearly cheaper. */
export function dearChat(
  chat: string,
  rows: readonly UsageRow[],
  models: readonly UsageModel[],
  advice: readonly UsageAdvice[],
): DearChat | undefined {
  const mine = rows
    .filter((r) => r.kind === "chat" && r.subject === chat)
    .map((r) => {
      const model = findModel(models, r.model)
      return { r, model, worth: r.cost || (model ? worthOf(r, model.rates) : 0) }
    })
    .toSorted((a, b) => b.worth - a.worth)
  const top = mine[0]
  const spent = mine.reduce((n, x) => n + x.worth, 0)
  if (!top?.model || spent < DEAR) return undefined
  const provider = rows.find((r) => r.kind === "model" && r.model === top.r.model)?.subject
  const quick = adviceFor(advice, provider, "fast")[0]
  const other = findModel(models, quick?.model)
  if (!quick || !other || other.model === top.model.model) return undefined
  const share = worthOf(top.r, other.rates) / worthOf(top.r, top.model.rates)
  if (!Number.isFinite(share) || share > CHEAPER) return undefined
  return {
    plan: mine.every((x) => x.r.plan > 0),
    spent,
    model: quick.name ?? quick.model,
    percent: Math.max(1, Math.round(share * 100)),
  }
}

const KEY = "popcan.modelHint"
const WEEK = 7 * 86_400_000

interface HintState {
  off: boolean
  at: number
}

export function readHint(text: string | null): HintState {
  if (text === "off") return { off: true, at: 0 }
  const at = Number(text)
  return { off: false, at: Number.isFinite(at) ? at : 0 }
}

export function hintState(): HintState {
  try {
    return readHint(localStorage.getItem(KEY))
  } catch {
    return { off: true, at: 0 }
  }
}

export function keepHint(value: number | "off"): void {
  try {
    localStorage.setItem(KEY, String(value))
  } catch {
    // A browser without storage never shows the hint.
  }
}

export const hintDue = (s: HintState, now: number): boolean => !s.off && (now - s.at >= WEEK || s.at > now)
