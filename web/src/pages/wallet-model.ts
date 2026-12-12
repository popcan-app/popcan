import {
  appColors,
  isPaint,
  type ActorKind,
  type AppColor,
  type LoyaltyCard,
  type NeedsYouTone,
  type Offer,
  type OfferKind,
  type OfferState,
  type PromoCode,
  type StepTrackStep,
  type SubscriptionCharge,
} from "@popcan/ui"
import type { WalletActInput, WalletCode, WalletItem, WalletTx } from "../api/api.gen"
import { t } from "../i18n"
import { clock, shortDate } from "../lib/format"
import { mediaSrc } from "../lib/media"

export type Kind = WalletItem["kind"]
export type Action = NonNullable<WalletItem["actions"]>[number]

const DAY = 86_400
const HOUR = 3_600

const appColorSet = new Set<string>(appColors)

export function colorOf(c?: string): AppColor | undefined {
  return c && appColorSet.has(c) ? (c as AppColor) : undefined
}

export function paintOf(it: Pick<WalletItem, "color" | "look">): string | undefined {
  if (colorOf(it.color)) return undefined
  if (isPaint(it.color)) return it.color
  const own = it.look?.color
  return isPaint(own) ? own : undefined
}

function chosen(c?: string): boolean {
  return Boolean(colorOf(c) || isPaint(c))
}

export function offerPaint(
  it: Pick<WalletItem, "color" | "look">,
  card?: Pick<WalletItem, "color" | "look">,
): string | undefined {
  return chosen(it.color) || !card || !chosen(card.color) ? paintOf(it) : paintOf(card)
}

export function iconSrc(it: Pick<WalletItem, "look">): string | undefined {
  return mediaSrc(it.look?.icon)
}

export function actorKind(k: string): ActorKind {
  return (["you", "agent", "mcp", "skill", "task"] as const).find((a) => a === k) ?? "agent"
}

export function has(it: Pick<WalletItem, "actions">, action: string): boolean {
  return it.actions.includes(action)
}

export type ActName = NonNullable<WalletActInput["action"]>

const MONEY: ReadonlySet<string> = new Set(["checkout", "extend", "redeem", "topUp"])
const FINAL: ReadonlySet<string> = new Set(["cancel", "cancelTrial", "return", "stop"])

export const REVEAL_MS = 30_000

export function confirmKind(action: ActName | undefined): "money" | "final" | undefined {
  if (!action) return undefined
  if (MONEY.has(action)) return "money"
  return FINAL.has(action) ? "final" : undefined
}

export function actionRefOf(
  it: Pick<WalletItem, "actionRef" | "actionRefs">,
  action: ActName | undefined,
): string | undefined {
  return (action ? it.actionRefs[action] : it.actionRef) || undefined
}

export function actKey(id: string, action: ActName | undefined): string {
  return `${id} ${action ?? ""}`
}

export function withoutReveal(shown: Readonly<Record<string, string>>, id: string): Readonly<Record<string, string>> {
  if (!(id in shown)) return shown
  const { [id]: _, ...rest } = shown
  return rest
}

export function canOpen(it: Pick<WalletItem, "package" | "device">): boolean {
  return Boolean(it.package && it.device)
}

export function secondsLeft(deadline: number | undefined, nowMs: number): number {
  return deadline ? deadline - Math.floor(nowMs / 1000) : 0
}

export function daysLeft(deadline: number | undefined, nowMs: number): number {
  const s = secondsLeft(deadline, nowMs)
  return s <= 0 ? 0 : Math.ceil(s / DAY)
}

export function needTone(it: WalletItem, nowMs: number): NeedsYouTone {
  if (it.deadline && secondsLeft(it.deadline, nowMs) <= 0) return "danger"
  switch (it.kind) {
    case "subscription":
      return "danger"
    case "pass":
    case "order":
    case "giftcard":
      return "warn"
    case "ticket":
      return "primary"
    case "receipt":
      return "ok"
  }
  return "agent"
}

export function needValue(deadline: number | undefined, nowMs: number): string {
  if (!deadline) return ""
  const s = secondsLeft(deadline, nowMs)
  if (s <= 0) return t("wallet.needs.overdue")
  if (s < HOUR) return t("wallet.needs.minutes", { count: Math.max(1, Math.round(s / 60)) })
  if (s < DAY) return clock(deadline)
  if (s < 7 * DAY) return t("wallet.needs.days", { count: Math.ceil(s / DAY) })
  return shortDate(deadline)
}

export function selectedFromQuery(location: string): string | undefined {
  const q = location.split("?")[1]
  const id = q ? new URLSearchParams(q).get("item") : null
  return id && /^wal_[A-Za-z0-9]{1,36}$/.test(id) ? id : undefined
}

export type CodeFormat = WalletItem["codeFormat"]

const linearFormats: ReadonlySet<CodeFormat> = new Set([
  "code128",
  "code39",
  "code93",
  "ean13",
  "ean8",
  "upca",
  "upce",
  "itf",
  "codabar",
])

export function isLinear(format: CodeFormat): boolean {
  return linearFormats.has(format)
}

export function moduleMatrix(rows: readonly string[] | undefined): boolean[][] {
  return (rows ?? []).map((row) => Array.from(row, (c) => c === "1"))
}

export interface Drawn {
  bars?: readonly number[]
  modules?: boolean[][]
}

export function drawn(code: WalletCode | undefined): Drawn {
  if (!code) return {}
  if (code.bars?.length) return { bars: code.bars }
  return code.modules?.length ? { modules: moduleMatrix(code.modules) } : {}
}

export function squareModules(code: WalletCode | undefined): boolean[][] {
  return drawn(code).modules ?? moduleMatrix(code?.qr)
}

export interface Page {
  items: WalletItem[]
  next?: string
}

export async function listAll(list: (cursor?: string) => Promise<Page>, cursor?: string): Promise<Page> {
  const page = await list(cursor)
  if (!page.next) return { items: page.items }
  const rest = await listAll(list, page.next)
  return { items: [...page.items, ...rest.items] }
}

export const PRINTED_MAX = 40

export function printedNumber(it: Pick<WalletItem, "number">): string | undefined {
  return it.number && it.number.length <= PRINTED_MAX ? it.number : undefined
}

export function hasCode(it: Pick<WalletItem, "number" | "codeValue">): boolean {
  return Boolean(it.codeValue || it.number)
}

export function faceCode(it: Pick<WalletItem, "code" | "codeFormat">): Drawn {
  return it.codeFormat === "none" ? {} : drawn(it.code)
}

export function logoSrc(it: Pick<WalletItem, "data" | "look" | "sharpened">): string | undefined {
  return mediaSrc(it.data.logo, it.sharpened?.includes("logo")) ?? iconSrc(it)
}

export function toLoyaltyCard(it: WalletItem): LoyaltyCard {
  const d = it.data
  const stamps = d.stamps?.length === 2 ? { have: d.stamps[0] ?? 0, of: d.stamps[1] ?? 0 } : undefined
  return {
    id: it.id,
    name: it.app || it.title,
    kind: it.subtitle ?? "",
    balance: it.balance ?? "",
    unit: it.unit || undefined,
    note: d.note ? d.note.split("\n")[0] : undefined,
    tier: d.tier || undefined,
    color: colorOf(it.color),
    paint: paintOf(it),
    number: printedNumber(it),
    stamps,
  }
}

export function offerKind(it: WalletItem): OfferKind {
  if (it.data.offerKind) return it.data.offerKind
  if (has(it, "activate")) return "activate"
  if (hasCode(it)) return isLinear(it.codeFormat) ? "coupon" : "code"
  return "info"
}

export function offerState(it: WalletItem, running: ReadonlySet<string>): OfferState {
  if (it.status === "done") return "done"
  if (it.status === "later") return "later"
  if (running.has(it.id)) return "activating"
  return offerKind(it) === "info" ? "info" : "todo"
}

export type OfferBase = Omit<Offer, "icon" | "modules" | "bars">

export function toOffer(
  it: WalletItem,
  running: ReadonlySet<string>,
  card?: Pick<WalletItem, "color" | "look">,
): OfferBase {
  const d = it.data
  return {
    id: it.id,
    kind: offerKind(it),
    state: offerState(it, running),
    title: it.title,
    badge: d.badge ?? "",
    text: it.subtitle ?? "",
    until: it.deadline ? shortDate(it.deadline) : "",
    tone: d.tone || "primary",
    source: actorKind(it.by.kind),
    sourceDetail: it.by.name || undefined,
    details: d.details || d.note || undefined,
    terms: d.terms,
    code: printedNumber(it),
    image: mediaSrc(d.image, it.sharpened?.includes("image")),
    paint: d.image || d.tone ? undefined : offerPaint(it, card),
  }
}

export function liveOffer(it: Pick<WalletItem, "status">): boolean {
  return it.status !== "expired" && it.status !== "archived"
}

export interface CardOffers {
  card: WalletItem
  offers: WalletItem[]
}

export function offersByCard(cards: readonly WalletItem[], offers: readonly WalletItem[]): CardOffers[] {
  const by = new Map<string, WalletItem[]>()
  for (const o of offers) {
    if (o.kind !== "offer" || o.status !== "active" || !o.parentId) continue
    by.set(o.parentId, [...(by.get(o.parentId) ?? []), o])
  }
  return cards.flatMap((card) => {
    const list = by.get(card.id)
    return list ? [{ card, offers: list }] : []
  })
}

export function canFindOffers(it: Pick<WalletItem, "kind" | "actions"> | undefined): boolean {
  return it?.kind === "card" && has(it, "refresh")
}

export type OfferFilter = "all" | OfferKind

const offerKinds: readonly OfferKind[] = ["activate", "code", "coupon", "info"]

export function offerFilters(offers: readonly Pick<OfferBase, "kind">[]): OfferFilter[] {
  return ["all", ...offerKinds.filter((k) => offers.some((o) => o.kind === k))]
}

export function filterOffers<T extends Pick<OfferBase, "kind">>(offers: readonly T[], filter: OfferFilter): T[] {
  return offers.filter((o) => filter === "all" || o.kind === filter)
}

export function activatable(items: readonly WalletItem[], running: ReadonlySet<string>): string[] {
  return items
    .filter((it) => has(it, "activate") && offerState(it, running) === "todo" && offerKind(it) === "activate")
    .map((it) => it.id)
}

export function promoCode(it: WalletItem): string {
  return it.number || it.title
}

export function toPromoCode(it: WalletItem, nowMs: number): PromoCode {
  const left = secondsLeft(it.deadline, nowMs)
  const used =
    it.status === "done" || it.status === "expired" || it.status === "archived" || (!!it.deadline && left <= 0)
  return {
    code: promoCode(it),
    what: it.subtitle || it.title,
    appName: it.app || it.title,
    color: colorOf(it.color) ?? "slate",
    until: it.deadline ? shortDate(it.deadline) : "",
    daysLeft: it.deadline ? daysLeft(it.deadline, nowMs) : undefined,
    state: used ? "used" : it.deadline && left < DAY ? "expiring" : "active",
    source: actorKind(it.by.kind),
    found: it.data.found || undefined,
  }
}

export function orderSteps(it: WalletItem): StepTrackStep[] {
  return (it.data.steps ?? []).map((label, i) => ({ id: String(i), label }))
}

export function orderLocker(
  it: WalletItem,
  nowMs: number,
): { number: string; daysLeft: number; days: number } | undefined {
  if (!it.data.locker) return undefined
  const left = daysLeft(it.deadline, nowMs)
  return { number: it.data.locker, daysLeft: left, days: Math.max(it.data.pickupDays ?? 0, left, 1) }
}

export function returnWindow(it: WalletItem, nowMs: number): { daysLeft: number; days: number } | undefined {
  const days = it.data.returnDays ?? 0
  if (!days || !it.deadline || it.status !== "active") return undefined
  const left = daysLeft(it.deadline, nowMs)
  return left > 0 ? { daysLeft: Math.min(left, days), days } : undefined
}

export function warranty(it: WalletItem): { value: string; until: string } | undefined {
  const d = it.data
  return d.warranty ? { value: d.warranty, until: d.warrantyUntil ? shortDate(d.warrantyUntil) : "" } : undefined
}

export function charges(tx: readonly WalletTx[]): SubscriptionCharge[] {
  return tx.map((r) => ({ id: String(r.id), what: r.what, date: shortDate(r.at), amount: r.amount ?? "" }))
}

export function chargesInYear(tx: readonly WalletTx[], nowMs: number): number {
  const since = Math.floor(nowMs / 1000) - 365 * DAY
  return tx.filter((r) => r.at >= since).length
}

export function trialOf(it: WalletItem): { endsOn: string; priceAfter: string } | undefined {
  const d = it.data
  if (!d.trial || d.trialKept || it.status !== "active") return undefined
  const price = d.price ?? ""
  return {
    endsOn: it.deadline ? shortDate(it.deadline) : "",
    priceAfter: d.period ? `${price} ${t(`wallet.subs.price.${d.period}`)}` : price,
  }
}

export interface Money {
  value: number
  prefix: string
  suffix: string
}

export function parseMoney(s: string | undefined): Money | undefined {
  if (!s || s.length > 40) return undefined
  let i = 0
  while (i < s.length && !/[0-9]/.test(s[i] ?? "")) i++
  let j = s.length
  while (j > i && !/[0-9]/.test(s[j - 1] ?? "")) j--
  if (i >= j) return undefined
  const raw = s.slice(i, j).replace(/[\s\u00a0\u202f']/g, "")
  if (!/^[0-9.,]+$/.test(raw)) return undefined
  const last = Math.max(raw.lastIndexOf("."), raw.lastIndexOf(","))
  const decimal = last >= 0 && raw.length - last - 1 <= 2
  const whole = (decimal ? raw.slice(0, last) : raw).replace(/[.,]/g, "")
  const frac = decimal ? raw.slice(last + 1) : ""
  if (!/^[0-9]+$/.test(whole)) return undefined
  return { value: Number(`${whole}.${frac || "0"}`), prefix: s.slice(0, i).trim(), suffix: s.slice(j).trim() }
}

export function monthlyTotal(subs: readonly WalletItem[]): string {
  let sum = 0
  let unit: Pick<Money, "prefix" | "suffix"> | undefined
  for (const s of subs) {
    if (s.kind !== "subscription" || s.status !== "active" || (s.data.trial && !s.data.trialKept)) continue
    const m = parseMoney(s.data.price)
    if (!m) continue
    if (unit && (unit.prefix !== m.prefix || unit.suffix !== m.suffix)) return ""
    unit = m
    sum += s.data.period === "year" ? m.value / 12 : m.value
  }
  if (!unit) return ""
  return `${unit.prefix}${sum.toFixed(2)}${unit.suffix ? ` ${unit.suffix}` : ""}`
}

export function ticketWhen(it: WalletItem): { date: string; time: string } {
  return it.deadline ? { date: shortDate(it.deadline), time: clock(it.deadline) } : { date: "", time: "" }
}

export type Badge = { tone: "warn" | "danger" | "primary" | "agent" | "neutral" | "ok"; label: string } | undefined

export function rowBadge(it: WalletItem, nowMs: number): Badge {
  switch (it.status) {
    case "done":
      return { tone: "ok", label: t("wallet.status.isDone") }
    case "later":
      return { tone: "neutral", label: t("wallet.status.isLater") }
    case "expired":
      return { tone: "danger", label: t("wallet.status.isExpired") }
    case "archived":
      return { tone: "neutral", label: t("wallet.status.isArchived") }
  }
  const soon = it.deadline !== undefined && it.deadline > 0 && secondsLeft(it.deadline, nowMs) < DAY
  switch (it.kind) {
    case "order":
      if (it.data.locker) return { tone: "warn", label: t("wallet.orders.locker.tag") }
      return soon ? { tone: "agent", label: t("wallet.tag.today") } : undefined
    case "ticket":
      return soon ? { tone: "primary", label: t("wallet.tag.today") } : undefined
    case "subscription":
      if (trialOf(it)) return { tone: "danger", label: t("wallet.subs.tag.trial") }
      return it.data.idleDays ? { tone: "warn", label: t("wallet.subs.tag.unused") } : undefined
    case "receipt": {
      const w = returnWindow(it, nowMs)
      return w
        ? { tone: w.daysLeft < 10 ? "warn" : "neutral", label: t("wallet.receipts.return.tag", { count: w.daysLeft }) }
        : undefined
    }
    case "giftcard":
      return it.deadline && secondsLeft(it.deadline, nowMs) < 30 * DAY
        ? { tone: "warn", label: t("wallet.gifts.tag.soon") }
        : undefined
    case "promo": {
      const p = toPromoCode(it, nowMs)
      if (p.state === "used") return { tone: "neutral", label: t("wallet.tag.used") }
      return p.state === "expiring" ? { tone: "warn", label: t("wallet.tag.today") } : undefined
    }
  }
  return undefined
}

export function rowDescription(it: WalletItem): string {
  const d = it.data
  switch (it.kind) {
    case "order": {
      const step = d.steps?.[d.step ?? 0]
      return [step, it.deadline ? shortDate(it.deadline) : ""].filter(Boolean).join(" · ")
    }
    case "ticket": {
      const w = ticketWhen(it)
      return [w.date, w.time].filter(Boolean).join(" · ")
    }
    case "subscription":
      if (d.price && d.period && it.deadline)
        return t(`wallet.subs.description.${d.period}`, { price: d.price, date: shortDate(it.deadline) })
      return d.price ?? ""
    case "receipt":
      return [shortDate(it.createdAt), d.total].filter(Boolean).join(" · ")
    case "giftcard":
      if (it.balance && d.total && it.deadline)
        return t("wallet.gifts.description", { left: it.balance, total: d.total, date: shortDate(it.deadline) })
      return it.balance ?? ""
    case "pass":
      return [it.balance, it.unit].filter(Boolean).join(" ")
    case "promo":
      return it.subtitle || it.title
  }
  return (
    [it.app, it.balance && `${it.balance} ${it.unit ?? ""}`.trim(), it.balance && it.balanceValue]
      .filter(Boolean)
      .join(" · ") || ""
  )
}

export function parcelSource(messageId: string): string | undefined {
  return /^[A-Za-z0-9_.:@-]{1,150}$/.test(messageId) ? `mail:${messageId}` : undefined
}
