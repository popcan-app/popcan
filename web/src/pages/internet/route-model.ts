import type { Condition, Rule, RulesInput, RulesView, TestResult } from "../../api/api.gen"
import { t } from "../../i18n"
import { validDomain } from "./dns-model"
import { BLOCK, DIRECT } from "./exits-model"

export const MAX_RULES = 200
export const MAX_CONDITIONS = 8
export const MAX_NOTE = 200

export type ConditionKind = Condition["kind"]
export const CONDITION_KINDS: readonly ConditionKind[] = ["app", "domain", "net", "time"]

export type View = "route" | "vpn" | "dns"

export function viewOf(value: string | null): View {
  return value === "vpn" || value === "dns" ? value : "route"
}

export interface DeepLink {
  view: View
  app: string
}

export function deepLink(query: URLSearchParams): DeepLink {
  return {
    view: viewOf(query.get("view")),
    app: (query.get("app") ?? "").slice(0, 255),
  }
}

export function viewPath(view: View, keep?: URLSearchParams): string {
  const q = new URLSearchParams()
  if (view !== "route") q.set("view", view)
  if (view === "route" && keep) {
    const app = keep.get("app")
    if (app) q.set("app", app)
  }
  const s = q.toString()
  return s ? `/internet?${s}` : "/internet"
}

export function routingLink(pkg: string): string {
  const q = new URLSearchParams({ app: pkg })
  return `/internet?${q.toString()}`
}

/** The apps the rules name, after the one the page was opened for. */
export function linkedApps(rules: readonly Rule[], opened: string, limit = 12): string[] {
  const named = rules.flatMap((r) => r.conditions.filter((c) => c.kind === "app").map((c) => c.value.trim()))
  return [...new Set([opened, ...named])].filter((app) => app.includes(".") && !app.includes("*")).slice(0, limit)
}

export function splitAppTarget(value: string): { pkg: string; user: string } {
  const at = value.lastIndexOf("@")
  if (at <= 0) return { pkg: value, user: "" }
  const user = value.slice(at + 1)
  if (!/^\d+$/.test(user)) return { pkg: value, user: "" }
  return { pkg: value.slice(0, at), user }
}

export function joinAppTarget(pkg: string, user: string): string {
  const cleanPkg = pkg.trim()
  if (!cleanPkg) return ""
  const cleanUser = user.trim()
  return cleanUser && cleanUser !== "0" && cleanUser !== "*" ? `${cleanPkg}@${cleanUser}` : cleanPkg
}

const timeRe = /^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$/

function validPrefix(v: string): boolean {
  const slash = v.lastIndexOf("/")
  if (slash <= 0) return false
  const addr = v.slice(0, slash)
  const bits = v.slice(slash + 1)
  if (!/^\d{1,3}$/.test(bits)) return false
  const n = Number(bits)
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(addr)) return n <= 32 && addr.split(".").every((p) => Number(p) <= 255)
  return addr.includes(":") && /^[0-9a-fA-F:.]+$/.test(addr) && n <= 128
}

export function normalizeCondition(c: Condition): Condition {
  const v = c.value.trim()
  if (c.kind === "domain") return { kind: c.kind, value: v.toLowerCase().replace(/\.$/, "") }
  if (c.kind === "time") return { kind: c.kind, value: v.replace(/\s/g, "").replace("–", "-") }
  return { kind: c.kind, value: v }
}

export function checkCondition(raw: Condition): boolean {
  const { kind, value } = normalizeCondition(raw)
  if (kind === "domain") return validDomain(value)
  if (kind === "net") return value === "local" || validPrefix(value)
  if (kind === "time") return timeRe.test(value)
  if (value === "" || value.length > 255) return false
  const at = value.indexOf("@")
  if (at >= 0) {
    const user = value.slice(at + 1)
    return at > 0 && /^\d+$/.test(user) && Number(user) <= 999
  }
  return true
}

export function splitTime(value: string): [string, string] {
  const [from = "", to = ""] = value.split("-")
  return [from, to]
}

export function joinTime(from: string, to: string): string {
  return `${from}-${to}`
}

export interface DraftCondition extends Condition {
  key: number
}

export interface RuleDraft {
  id: string
  enabled: boolean
  conditions: DraftCondition[]
  exit: string
  note: string
}

export function draftOf(rule: Rule | undefined, id: string, exit: string): RuleDraft {
  if (!rule) return { id, enabled: true, conditions: [{ kind: "app", value: "", key: 0 }], exit, note: "" }
  return {
    id: rule.id,
    enabled: rule.enabled,
    conditions: rule.conditions.map((c, key) => ({ kind: c.kind, value: c.value, key })),
    exit: rule.exit,
    note: rule.note ?? "",
  }
}

export function draftProblems(d: RuleDraft): number[] {
  const bad: number[] = []
  d.conditions.forEach((c, i) => {
    if (!checkCondition(c)) bad.push(i)
  })
  return bad
}

export function draftReady(d: RuleDraft): boolean {
  return (
    d.conditions.length > 0 &&
    d.conditions.length <= MAX_CONDITIONS &&
    draftProblems(d).length === 0 &&
    d.exit !== "" &&
    d.note.length <= MAX_NOTE
  )
}

export function nextKey(conditions: readonly DraftCondition[]): number {
  return conditions.reduce((n, c) => Math.max(n, c.key + 1), 0)
}

export function ruleOf(d: RuleDraft): Rule {
  const note = d.note.trim()
  const rule: Rule = { id: d.id, enabled: d.enabled, conditions: d.conditions.map(normalizeCondition), exit: d.exit }
  if (note) rule.note = note
  return rule
}

export function nextRuleId(rules: readonly Pick<Rule, "id">[]): string {
  const ids = new Set(rules.map((r) => r.id))
  let n = 1
  for (const r of rules) {
    const m = /^r(\d{1,9})$/.exec(r.id)
    if (m) n = Math.max(n, Number(m[1]) + 1)
  }
  while (ids.has(`r${n}`)) n++
  return `r${n}`
}

export type RulesBase = Pick<RulesView, "default" | "rules" | "version">

export function applyDraft(base: RulesBase, draft: RuleDraft, isNew: boolean): { body: RulesInput; index: number } {
  const found = isNew ? -1 : base.rules.findIndex((r) => r.id === draft.id)
  const index = found < 0 ? base.rules.length : found
  const rules = [...base.rules]
  rules[index] = { ...ruleOf(draft), id: isNew ? nextRuleId(base.rules) : draft.id }
  return { body: { default: base.default, rules, version: base.version }, index }
}

/** The rules with the one of this id at another place. */
export function movedRule(rules: readonly Rule[], id: string, place: number): Rule[] {
  const at = rules.findIndex((r) => r.id === id)
  const rule = rules[at]
  return rule ? rules.toSpliced(at, 1).toSpliced(place, 0, rule) : [...rules]
}

export interface KitRuleState {
  id: string
  enabled: boolean
  exitId: string
}

export function applyKitRules(rules: readonly Rule[], kit: readonly KitRuleState[]): Rule[] {
  const byId = new Map(rules.map((r) => [r.id, r]))
  return kit.flatMap((k) => {
    const r = byId.get(k.id)
    return r ? [{ ...r, enabled: k.enabled, exit: k.exitId }] : []
  })
}

export function ruleErrors(problems: Readonly<Record<string, string>>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [id, code] of Object.entries(problems)) {
    if (id === "default") continue
    out[id] = code === "exit" ? t("internetp.route.problem.exit") : t("internetp.route.problem.other")
  }
  return out
}

export function defaultProblem(problems: Readonly<Record<string, string>>): string | undefined {
  return problems.default ? t("internetp.route.problem.default") : undefined
}

export function hitsText(rule: Pick<Rule, "id" | "enabled">, hits: Readonly<Record<string, number>>): string {
  if (!rule.enabled) return t("common.state.off")
  return t("internetp.route.hits", { count: hits[rule.id] ?? 0 })
}

export interface ConditionNames {
  app: (pkg: string) => string
}

export function conditionValue(c: Condition, names: ConditionNames): string {
  if (c.kind === "app") return names.app(c.value)
  if (c.kind === "net") return c.value === "local" ? t("internetp.route.net.local") : c.value
  if (c.kind === "time") return c.value.replace("-", "–")
  return c.value
}

export function referencedExits(view: Pick<RulesView, "default" | "rules"> | undefined): string[] {
  if (!view) return []
  return [view.default, ...view.rules.map((r) => r.exit)].filter((e) => e !== "" && e !== DIRECT && e !== BLOCK)
}

export function staleText(latest: Pick<RulesView, "rules"> | undefined, id: string, isNew: boolean): string {
  const gone = !isNew && latest !== undefined && !latest.rules.some((r) => r.id === id)
  return gone ? t("internetp.rule.gone") : t("internetp.rule.stale")
}

export function testStamp(version: number, link: DeepLink): string {
  return JSON.stringify([version, link.app])
}

export function testRuleNumber(r: TestResult): number | null {
  return r.source === "rule" && r.index >= 0 ? r.index + 1 : null
}

export function testNote(r: TestResult): string | undefined {
  if (r.reason === "exit-missing") return t("internetp.route.test.missing")
  if (r.reason === "uid-unknown") return t("internetp.route.test.uid")
  if (r.reason === "strictest-app" || r.reason === "several-exits") return t("internetp.route.test.strictest")
  if (r.source === "phone") return t("internetp.route.test.phone")
  if (r.source === "app") return t("internetp.route.test.appChoice")
  return undefined
}
