import {
  isPaint,
  offerColor,
  type ChallengeRowData,
  type CouponTileData,
  type OfferDetail,
  type OfferTileData,
  type PurchaseRowData,
} from "@popcan/ui"
import type { TableLine, TablePage, WalletCategory, WalletItem, WalletOffer, WalletOffers } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { clock, exactCount, shortDate } from "../../lib/format"
import { mediaSrc } from "../../lib/media"
import { colorOf, drawn, hasCode, parseMoney, printedNumber } from "../wallet-model"

export type OfferType = WalletOffer["type"]
export const offerTypes: readonly OfferType[] = ["product", "coupon", "challenge", "points", "ticket"]
export const offerSorts = ["you", "discount", "ends", "name"] as const
export type OfferSort = (typeof offerSorts)[number]

export const FEW_OFFERS = 13
/** How long a tile says "Turning on" when the skill never reports. */
export const TURNING_MS = 60_000

export interface OfferFilters {
  type?: OfferType
  category: string
  q: string
  sort: OfferSort
}

export function filtersOf(location: string): OfferFilters {
  const q = new URLSearchParams(location.split("?")[1])
  return {
    type: offerTypes.find((x) => x === q.get("type")),
    category: (q.get("category") ?? "").slice(0, 100),
    q: (q.get("q") ?? "").slice(0, 200),
    sort: offerSorts.find((x) => x === q.get("sort")) ?? "you",
  }
}

export function withFilters(location: string, change: Partial<OfferFilters>): string {
  const [path = "/", search] = location.split("?")
  const q = new URLSearchParams(search)
  for (const [key, value] of Object.entries(change)) {
    if (value && !(key === "sort" && value === "you")) q.set(key, value)
    else q.delete(key)
  }
  return q.size > 0 ? `${path}?${q}` : path
}

/** The type that is shown: the one asked for, or the first that has something. */
export function shownType(asked: OfferType | undefined, types: WalletOffers["types"] | undefined): OfferType {
  const want = asked ?? "product"
  if (!types || types.length === 0 || types.some((x) => x.id === want)) return want
  return offerTypes.find((x) => x === types[0]?.id) ?? want
}

export interface Around {
  categories: readonly WalletCategory[]
  running: ReadonlySet<string>
  /** Seconds */
  now: number
}

type Offered = Pick<
  WalletOffer,
  "badge" | "deadline" | "discount" | "from" | "image" | "category" | "color" | "key" | "id" | "points"
>

export const markOf = (o: Pick<Offered, "badge" | "discount">): string | undefined =>
  o.discount ? t("wallet.shop.offer.off", { percent: o.discount }) : o.badge || undefined

export function whenOf(o: Pick<WalletOffer, "from" | "deadline" | "type">, now: number): string | undefined {
  if (o.from && o.from > now) return t("wallet.shop.offer.from", { date: shortDate(o.from) })
  if (!o.deadline) return undefined
  const date = shortDate(o.deadline)
  return o.type === "ticket" ? t("wallet.shop.offer.drawn", { date }) : t("wallet.shop.offer.until", { date })
}

const pointsWord = (n: number) => t("wallet.shop.offer.points", { count: n })

function looks(o: Offered, categories: readonly WalletCategory[]) {
  const category = categories.find((c) => c.id === o.category)
  const color = colorOf(o.color)
  const paint = isPaint(o.color) ? o.color : undefined
  return {
    image: mediaSrc(o.image) ?? mediaSrc(category?.image),
    fallback: category?.name,
    color: color ?? (paint ? undefined : offerColor(o.key || o.id)),
    paint: color ? undefined : paint,
  }
}

function stateOf(o: WalletOffer, running: ReadonlySet<string>): "off" | "turning" | "on" | undefined {
  if (o.status === "done") return undefined
  if (o.state === "on") return "on"
  if (!o.canTurnOn) return undefined
  return running.has(o.id) ? "turning" : "off"
}

function priced(o: WalletOffer): Pick<OfferTileData, "price" | "unit"> {
  if (!o.points || (o.type !== "points" && o.type !== "challenge")) return { price: o.price || undefined }
  if (o.type === "challenge")
    return { price: t("wallet.shop.offer.gives", { count: o.points }), unit: pointsWord(o.points) }
  const unit = pointsWord(o.points)
  return { price: exactCount(o.points), unit: o.price ? t("wallet.shop.worth", { unit, value: o.price }) : unit }
}

export function toTile(o: WalletOffer, { categories, now }: Around): OfferTileData {
  return {
    id: o.id,
    title: o.title,
    text: o.subtitle || undefined,
    ...looks(o, categories),
    mark: markOf(o),
    ...priced(o),
    oldPrice: o.oldPrice || undefined,
    until: whenOf(o, now),
    status:
      o.status === "done" ? t("wallet.shop.offer.used") : o.state === "on" ? t("wallet.shop.offer.on") : undefined,
    personal: o.personal,
  }
}

export function toCoupon(o: WalletOffer, { categories, running, now }: Around): CouponTileData {
  const { image, color, paint } = looks(o, categories)
  const mark = markOf(o)
  const { price, unit } = priced(o)
  const worth = [price, unit].filter(Boolean).join(" ")
  return {
    id: o.id,
    title: o.title,
    head: mark ?? (worth || undefined),
    text: [mark ? worth : "", o.subtitle].filter(Boolean).join(", ") || undefined,
    image,
    color,
    paint,
    until: o.status === "done" ? t("wallet.shop.offer.used") : whenOf(o, now),
    state: stateOf(o, running),
  }
}

export function toChallenge(o: WalletOffer, { categories, now }: Around): ChallengeRowData {
  const { price: reward, unit } = priced(o)
  return {
    id: o.id,
    title: o.title,
    text: o.subtitle || undefined,
    image: looks(o, categories).image,
    progress: o.progress ?? 0,
    reward,
    unit,
    until: o.status === "done" ? t("wallet.shop.offer.used") : whenOf(o, now),
  }
}

/** What the lower price saves, when both are one number in one currency. */
export function savingOf(price: string | undefined, oldPrice: string | undefined): string | undefined {
  const now = parseMoney(price)
  const before = parseMoney(oldPrice)
  if (!now || !before || now.prefix !== before.prefix || now.suffix !== before.suffix || before.value <= now.value)
    return undefined
  const left = (before.value - now.value).toFixed(2)
  const value = /,\d{1,2}(?!\d)/.test(price ?? "") ? left.replace(".", ",") : left
  return `${now.prefix}${value}${now.suffix ? ` ${now.suffix}` : ""}`
}

function valid(o: WalletOffer): string | undefined {
  if (o.from && o.deadline)
    return t("wallet.shop.offer.validRange", { from: shortDate(o.from), until: shortDate(o.deadline) })
  return whenOf(o, 0)
}

/** An opened offer: what its tile says at once, the rest when it was read whole. */
export function toDetail(
  o: WalletOffer,
  full: WalletItem | undefined,
  around: Around,
  cardHasCode: boolean,
): OfferDetail {
  const { fallback, ...look } = looks(o, around.categories)
  const own = full && hasCode(full) ? full : undefined
  const saving = savingOf(o.price, o.oldPrice)
  const when = valid(o)
  const state = stateOf(o, around.running)
  return {
    id: o.id,
    title: o.title,
    text: [o.subtitle, fallback].filter(Boolean).join(". ") || undefined,
    details: [full?.data.details, full?.data.note].filter(Boolean).join("\n") || undefined,
    ...look,
    fallback,
    mark: markOf(o),
    ...priced(o),
    oldPrice: o.oldPrice || undefined,
    saving: saving && t("wallet.shop.offer.youSave", { amount: saving }),
    progress: o.type === "challenge" ? (o.progress ?? 0) : undefined,
    fields: [
      ...(when ? [{ id: "valid", label: t("wallet.shop.offer.valid"), value: when }] : []),
      ...(full?.data.fields ?? []).map((f, i) => ({ id: String(i), label: f.label, value: f.value })),
    ],
    terms: full?.data.terms,
    state,
    hint: o.type === "product" && !o.state && cardHasCode && !o.hasCode ? t("wallet.shop.offer.showCard") : undefined,
    code: own ? printedNumber(own) : undefined,
    ...(own ? drawn(own.code) : {}),
  }
}

const bare = (s: string | undefined) => (s ?? "").replace(/[^\p{L}\p{N}]/gu, "").toLowerCase()

/** Up to three facts of a card that do not say its number again. */
export function factsOf(it: WalletItem): { label: string; value: string }[] {
  const number = bare(it.number)
  return (it.data.fields ?? []).filter((f) => !number || bare(f.value) !== number).slice(0, 3)
}

const weekday = new Intl.DateTimeFormat(locale, { weekday: "short" })
const longDate = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "short" })
const month = new Intl.DateTimeFormat(locale, { month: "long", year: "numeric" })

const MAX_SECONDS = 8.64e12

const seconds = (v: unknown): number | undefined =>
  typeof v === "number" && Number.isFinite(v) && v > 0 && v < MAX_SECONDS ? v : undefined

function words(v: unknown): string {
  if (typeof v === "string") return v
  return typeof v === "number" && Number.isFinite(v) ? new Intl.NumberFormat(locale).format(v) : ""
}

export function money(v: unknown, currency: string | undefined): string {
  if (typeof v !== "number" || !Number.isFinite(v)) return words(v)
  if (!currency || !/^[A-Za-z]{3}$/.test(currency)) return words(v)
  return new Intl.NumberFormat(locale, { style: "currency", currency }).format(v)
}

export interface Purchase extends PurchaseRowData {
  id: string
  key: unknown
  spared?: string
  month?: string
  date?: string
  extra: readonly { id: string; label: string; value: string }[]
}

function plainLine(page: TablePage): TableLine {
  const names = page.columns.map((c) => c.name)
  return { title: names[0] ?? "", amount: names.at(-1) ?? "" }
}

export function purchasesOf(page: TablePage, offset = 0): Purchase[] {
  const line = page.row ?? plainLine(page)
  const at = new Map(page.columns.map((c, i) => [c.name, i]))
  const named = new Set([line.title, line.amount, line.date, line.note, line.saved])
  return page.rows.map((row, i) => {
    const cell = (name: string | undefined): unknown => {
      const n = name === undefined ? undefined : at.get(name)
      return n === undefined ? undefined : row[n]
    }
    const when = cell(line.date)
    const time = seconds(when)
    const date = time === undefined ? undefined : new Date(time * 1000)
    const saved = cell(line.saved)
    const spared = saved === 0 ? "" : money(saved, line.currency)
    const key = page.keys?.[i] ?? undefined
    return {
      id: key === undefined ? `row-${offset + i}` : JSON.stringify(key),
      key,
      day: time === undefined ? words(when) || undefined : shortDate(time),
      weekday: date && weekday.format(date),
      month: date && month.format(date),
      date: date && time !== undefined ? `${longDate.format(date)}, ${clock(time)}` : words(when) || undefined,
      title: words(cell(line.title)),
      note: words(cell(line.note)) || undefined,
      amount: money(cell(line.amount), line.currency),
      saved: spared ? t("wallet.shop.purchases.saved", { amount: spared }) : undefined,
      spared: spared || undefined,
      extra: page.columns.flatMap((c, n) => {
        if (named.has(c.name)) return []
        const v = row[n]
        const s = seconds(v)
        const value =
          c.kind === "bool"
            ? t(v ? "views.table.yes" : "views.table.no")
            : s !== undefined && (c.kind === "date" || c.kind === "time")
              ? shortDate(s)
              : words(v)
        return value ? [{ id: c.name, label: c.label, value }] : []
      }),
    }
  })
}

export function byMonth(list: readonly Purchase[]): { month: string; list: Purchase[] }[] {
  const out: { month: string; list: Purchase[] }[] = []
  for (const p of list) {
    const last = out.at(-1)
    if (last && last.month === (p.month ?? "")) last.list.push(p)
    else out.push({ month: p.month ?? "", list: [p] })
  }
  return out
}
