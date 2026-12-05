import { selectionOf, toggleAll } from "../data-display/table"

export type SecretRefKind = "env" | "file"

export type SecretRefError =
  | "empty"
  | "too-long"
  | "control"
  | "no-scheme"
  | "unknown-scheme"
  | "env-name"
  | "file-path"
  | "file-traversal"

export type SecretRef = { ok: true; kind: SecretRefKind; target: string } | { ok: false; error: SecretRefError }

export const secretRefLimits = { maxLength: 1024, envNameMaxLength: 128 } as const

function isControl(code: number): boolean {
  return (
    code < 0x20 ||
    (code >= 0x7f && code <= 0x9f) ||
    code === 0x061c ||
    (code >= 0x200b && code <= 0x200f) ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2060 && code <= 0x2069) ||
    code === 0xfeff
  )
}

function hasControl(text: string): boolean {
  for (let index = 0; index < text.length; index += 1) {
    if (isControl(text.charCodeAt(index))) return true
  }
  return false
}

function isEnvName(name: string): boolean {
  if (name.length === 0 || name.length > secretRefLimits.envNameMaxLength) return false
  for (let index = 0; index < name.length; index += 1) {
    const code = name.charCodeAt(index)
    const letter = (code >= 0x41 && code <= 0x5a) || (code >= 0x61 && code <= 0x7a) || code === 0x5f
    const digit = code >= 0x30 && code <= 0x39
    if (!letter && !(digit && index > 0)) return false
  }
  return true
}

function checkFilePath(path: string): SecretRefError | null {
  if (!path.startsWith("/") || path.length < 2 || path.endsWith("/")) return "file-path"
  const parts = path.split("/")
  if (parts.some((part) => part === "..")) return "file-traversal"
  return null
}

export function parseSecretRef(input: string): SecretRef {
  if (input.length > secretRefLimits.maxLength * 2) return { ok: false, error: "too-long" }
  const value = input.trim()
  if (value.length === 0) return { ok: false, error: "empty" }
  if (value.length > secretRefLimits.maxLength) return { ok: false, error: "too-long" }
  if (hasControl(value)) return { ok: false, error: "control" }
  const colon = value.indexOf(":")
  if (colon <= 0) return { ok: false, error: "no-scheme" }
  const scheme = value.slice(0, colon)
  const target = value.slice(colon + 1)
  if (scheme === "env") {
    return isEnvName(target) ? { ok: true, kind: "env", target } : { ok: false, error: "env-name" }
  }
  if (scheme === "file") {
    const error = checkFilePath(target)
    return error ? { ok: false, error } : { ok: true, kind: "file", target }
  }
  return { ok: false, error: "unknown-scheme" }
}

export interface CapabilityDef {
  id: string
  label: string
  description?: string
  group: string
  risky?: boolean
}

export interface CapabilityGroupDef {
  id: string
  label: string
}

export interface CapabilityGroup {
  id: string
  label: string
  items: CapabilityDef[]
}

export function groupCapabilities(
  capabilities: readonly CapabilityDef[],
  groups: readonly CapabilityGroupDef[] = [],
): CapabilityGroup[] {
  const byId = new Map<string, CapabilityGroup>()
  for (const group of groups) {
    if (!byId.has(group.id)) byId.set(group.id, { id: group.id, label: group.label, items: [] })
  }
  const seen = new Set<string>()
  for (const capability of capabilities) {
    if (seen.has(capability.id)) continue
    seen.add(capability.id)
    let group = byId.get(capability.group)
    if (!group) {
      group = { id: capability.group, label: capability.group, items: [] }
      byId.set(capability.group, group)
    }
    group.items.push(capability)
  }
  return [...byId.values()].filter((group) => group.items.length > 0)
}

export function capabilitiesOf(ids: readonly string[], catalog: readonly CapabilityDef[]): CapabilityDef[] {
  const wanted = new Set(ids)
  const knownIds = new Set<string>()
  const known = catalog.filter((capability) => {
    if (!wanted.has(capability.id) || knownIds.has(capability.id)) return false
    knownIds.add(capability.id)
    return true
  })
  const unknown = [...wanted]
    .filter((id) => !knownIds.has(id))
    .map((id): CapabilityDef => ({ id, label: id, group: "", risky: true }))
  return [...known, ...unknown]
}

export function riskyOf(ids: readonly string[], catalog: readonly CapabilityDef[]): CapabilityDef[] {
  return capabilitiesOf(ids, catalog).filter((capability) => capability.risky)
}

export function groupState(group: CapabilityGroup, selected: readonly string[]): boolean | "indeterminate" {
  return selectionOf(
    group.items.map((item) => item.id),
    selected,
  )
}

export function toggleGroup(group: CapabilityGroup, selected: readonly string[]): string[] {
  return toggleAll(
    group.items.map((item) => item.id),
    selected,
  )
}

export function toggleId(selected: readonly string[], id: string, on: boolean): string[] {
  const without = selected.filter((other) => other !== id)
  return on ? [...without, id] : without
}

export type DeviceScope = { mode: "all" } | { mode: "some"; ids: readonly string[] }

export interface RelativeText {
  never: string
  justNow: string
  minutesAgo: (count: number) => string
  hoursAgo: (count: number) => string
  daysAgo: (count: number) => string
  noExpiry: string
  expired: string
  expiresInMinutes: (count: number) => string
  expiresInHours: (count: number) => string
  expiresInDays: (count: number) => string
}

export const defaultRelativeText: RelativeText = {
  never: "Never",
  justNow: "Just now",
  minutesAgo: (count) => `${count} min ago`,
  hoursAgo: (count) => `${count} h ago`,
  daysAgo: (count) => `${count} d ago`,
  noExpiry: "Never expires",
  expired: "Expired",
  expiresInMinutes: (count) => `Expires in ${count} min`,
  expiresInHours: (count) => `Expires in ${count} h`,
  expiresInDays: (count) => `Expires in ${count} d`,
}

const minute = 60_000
const hour = 60 * minute
const day = 24 * hour

export function formatAgo(
  then: number | null | undefined,
  now: number,
  text: RelativeText = defaultRelativeText,
): string {
  if (then === null || then === undefined || !Number.isFinite(then) || !Number.isFinite(now)) return text.never
  const elapsed = now - then
  if (elapsed < minute) return text.justNow
  if (elapsed < hour) return text.minutesAgo(Math.floor(elapsed / minute))
  if (elapsed < day) return text.hoursAgo(Math.floor(elapsed / hour))
  return text.daysAgo(Math.floor(elapsed / day))
}

export function formatExpiry(
  expiresAt: number | null | undefined,
  now: number,
  text: RelativeText = defaultRelativeText,
): string {
  if (expiresAt === null || expiresAt === undefined || !Number.isFinite(expiresAt)) return text.noExpiry
  if (!Number.isFinite(now)) return text.expired
  const left = expiresAt - now
  if (left <= 0) return text.expired
  if (left < hour) return text.expiresInMinutes(Math.max(1, Math.ceil(left / minute)))
  if (left < day) return text.expiresInHours(Math.ceil(left / hour))
  return text.expiresInDays(Math.ceil(left / day))
}

export function isExpired(expiresAt: number | null | undefined, now: number): boolean {
  if (expiresAt === null || expiresAt === undefined || !Number.isFinite(expiresAt)) return false
  return !Number.isFinite(now) || expiresAt <= now
}

export interface CurrencyFormat {
  currency?: string
  locale?: string
}

export function formatMoney(amount: number, { currency = "USD", locale = "en-US" }: CurrencyFormat = {}): string {
  const value = Number.isFinite(amount) ? amount : 0
  try {
    return new Intl.NumberFormat(locale, {
      style: "currency",
      currency,
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(value)
  } catch {
    return value.toFixed(2)
  }
}

export type BudgetParse = { ok: true; value: number | null } | { ok: false }

export const budgetLimits = { maxIntegerDigits: 9, maxFractionDigits: 2 } as const

function allDigits(part: string): boolean {
  for (let index = 0; index < part.length; index += 1) {
    const code = part.charCodeAt(index)
    if (code < 0x30 || code > 0x39) return false
  }
  return true
}

export function parseBudget(input: string): BudgetParse {
  if (input.length > 64) return { ok: false }
  const value = input.trim()
  if (value.length === 0) return { ok: true, value: null }
  const dot = value.indexOf(".")
  const whole = dot === -1 ? value : value.slice(0, dot)
  const fraction = dot === -1 ? "" : value.slice(dot + 1)
  if (whole.length === 0 && fraction.length === 0) return { ok: false }
  if (whole.length > budgetLimits.maxIntegerDigits || fraction.length > budgetLimits.maxFractionDigits) {
    return { ok: false }
  }
  if (!allDigits(whole) || !allDigits(fraction)) return { ok: false }
  if (dot !== -1 && fraction.length === 0) return { ok: false }
  return { ok: true, value: Number(`${whole || "0"}.${fraction || "0"}`) }
}

export type PasswordProblem = "required" | "short" | "long" | "same" | "mismatch"

export interface PasswordValues {
  current: string
  next: string
  confirm: string
}

export interface PasswordRules {
  minLength?: number
  maxLength?: number
  requireCurrent?: boolean
}

export interface PasswordProblems {
  current?: PasswordProblem
  next?: PasswordProblem
  confirm?: PasswordProblem
}

function codePoints(text: string): number {
  let count = 0
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index)
    if (code >= 0xd800 && code <= 0xdbff && index + 1 < text.length) {
      const next = text.charCodeAt(index + 1)
      if (next >= 0xdc00 && next <= 0xdfff) index += 1
    }
    count += 1
  }
  return count
}

export function checkPassword(
  values: PasswordValues,
  { minLength = 12, maxLength = 256, requireCurrent = true }: PasswordRules = {},
): PasswordProblems {
  const problems: PasswordProblems = {}
  const length = values.next.length > maxLength * 4 ? Number.POSITIVE_INFINITY : codePoints(values.next)
  if (requireCurrent && values.current.length === 0) problems.current = "required"
  if (values.next.length === 0) problems.next = "required"
  else if (length < minLength) problems.next = "short"
  else if (length > maxLength) problems.next = "long"
  else if (requireCurrent && values.next === values.current) problems.next = "same"
  if (values.confirm !== values.next) problems.confirm = "mismatch"
  return problems
}

export function hasProblems(problems: object): boolean {
  return Object.values(problems).some((problem) => problem !== undefined)
}

export interface NewTokenValues {
  name: string
  capabilities: readonly string[]
  scope: DeviceScope
  expiry: string
}

export type NewTokenProblem = "required" | "long" | "none"

export interface NewTokenProblems {
  name?: NewTokenProblem
  capabilities?: NewTokenProblem
  scope?: NewTokenProblem
}

export function checkNewToken(values: NewTokenValues, nameMaxLength = 64): NewTokenProblems {
  const problems: NewTokenProblems = {}
  const name = values.name.trim()
  if (name.length === 0) problems.name = "required"
  else if (name.length > nameMaxLength) problems.name = "long"
  if (values.capabilities.length === 0) problems.capabilities = "none"
  if (values.scope.mode === "some" && values.scope.ids.length === 0) problems.scope = "none"
  return problems
}

export interface DayFormat {
  locale?: string
  timeZone?: string
}

export function formatDay(at: number, { locale = "en-US", timeZone = "UTC" }: DayFormat = {}): string {
  if (!Number.isFinite(at) || Math.abs(at) > 8.64e15) return ""
  try {
    return new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", year: "numeric", timeZone }).format(at)
  } catch {
    return new Date(at).toISOString().slice(0, 10)
  }
}
