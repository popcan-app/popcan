import type { LoyaltyCard, OfferColors } from "@popcan/ui"
import type { WalletCode, WalletItem } from "../api/api.gen"
import { colorOf, drawn, paintOf, type Drawn, type Kind } from "../pages/wallet-model"
import { clip, isRecord, picture, records, texts, whole } from "./card-props"

const KINDS: readonly Kind[] = [
  "card",
  "giftcard",
  "offer",
  "order",
  "pass",
  "promo",
  "receipt",
  "subscription",
  "ticket",
]
const MAX_ITEMS = 12
const MAX_FIELDS = 6
const MAX_STEPS = 32
const MAX_TEXT = 300
const MAX_BARS = 2000
const MAX_MODULES = 200
const ASSET = /^asset:([0-9a-f]{64})$/

const TYPES = ["product", "coupon", "challenge", "points", "ticket"] as const
const MAX_STRIP = 5

/** An offer of a shop, alone or in the strip under its card. */
export interface WalletCardOffer {
  type: (typeof TYPES)[number]
  title: string
  text: string
  price: string
  oldPrice: string
  badge: string
  discount: number
  points: number
  from: number
  state: string
  personal: boolean
  ended: boolean
  color?: OfferColors["color"]
  paint?: string
}

export interface WalletCardCounts {
  offers: number
  ready: number
  canTurnOn: number
  purchases: number
}

export interface WalletCardItem {
  id: string
  title: string
  subtitle: string
  worth: string
  offer: WalletCardOffer
  strip: readonly (WalletCardOffer & { id: string; asset: string })[]
  counts?: WalletCardCounts
  kind: Kind
  face: LoyaltyCard
  code: Drawn
  asset: string
  lines: readonly string[]
  steps: readonly string[]
  step: number
  done: boolean
  fields: readonly { id: string; label: string; value: string }[]
  deadline: number
  inPopcan: boolean
}

export interface WalletCardData {
  items: readonly WalletCardItem[]
  total: number
  more: boolean
  saved?: "added" | "updated"
  readAt: number
  link: string
  shop?: { title: string; category: string }
}

const numbers = (v: unknown) =>
  Array.isArray(v) && v.length <= MAX_BARS && v.every((n) => typeof n === "number" && n > 0 && n < 1000)
    ? (v as number[])
    : undefined
const rows = (v: unknown) =>
  Array.isArray(v) && v.length <= MAX_MODULES && v.every((r) => typeof r === "string" && r.length <= MAX_MODULES)
    ? (v as string[])
    : undefined

function readCode(raw: unknown): Drawn {
  if (!isRecord(raw)) return {}
  return drawn({ bars: numbers(raw.bars), modules: rows(raw.modules) } as WalletCode)
}

const assetOf = (v: unknown) => ASSET.exec(clip(v, MAX_TEXT))?.[1] ?? ""

function readOffer(raw: Record<string, unknown>): WalletCardOffer {
  const s = (k: string) => clip(raw[k], MAX_TEXT)
  const discount = whole(raw.discount)
  return {
    type: TYPES.find((x) => x === raw.type) ?? "product",
    title: s("title"),
    text: s("subtitle"),
    price: s("price"),
    oldPrice: s("oldPrice"),
    badge: s("badge"),
    discount: discount <= 100 ? discount : 0,
    points: whole(raw.points),
    from: whole(raw.from),
    state: s("state"),
    personal: raw.personal === true,
    ended: raw.status === "expired",
    color: colorOf(s("color")),
    paint: paintOf({ color: s("color"), look: { color: s("paint") } }),
  }
}

function readCounts(raw: unknown): WalletCardCounts | undefined {
  if (!isRecord(raw)) return undefined
  return {
    offers: whole(raw.offers),
    ready: whole(raw.ready),
    canTurnOn: whole(raw.canTurnOn),
    purchases: whole(raw.purchases),
  }
}

function readItem(raw: Record<string, unknown>): WalletCardItem | undefined {
  const kind = KINDS.find((k) => k === raw.kind)
  const title = clip(raw.title, MAX_TEXT)
  const id = clip(raw.id, 64)
  if (!kind || !id) return undefined
  const s = (k: string) => clip(raw[k], MAX_TEXT)
  const color = s("color")
  const stamps = Array.isArray(raw.stamps) ? (raw.stamps as unknown[]).map(whole) : []
  const app = s("app")
  const name = kind === "card" ? app || title : title || app
  const second = name === title ? app : title
  return {
    id,
    kind,
    title: name || "—",
    subtitle: s("subtitle"),
    worth: s("balanceValue"),
    offer: readOffer(raw),
    strip: records(raw.strip, MAX_STRIP).flatMap((x, i) => {
      const offer = readOffer(x)
      return offer.title ? [{ ...offer, id: clip(x.id, 64) || String(i), asset: assetOf(x.picture) }] : []
    }),
    counts: readCounts(raw.counts),
    face: {
      id,
      name: name || "—",
      kind: s("subtitle") || second,
      tier: s("tier") || undefined,
      balance: s("balance") || s("total") || s("price") || s("badge"),
      unit: s("balance") ? s("unit") || undefined : undefined,
      color: colorOf(color),
      paint: paintOf({ color, look: { color: s("paint") } }),
      number: kind === "card" ? s("number") || undefined : undefined,
      stamps: stamps.length === 2 ? { have: stamps[0] ?? 0, of: stamps[1] ?? 0 } : undefined,
      note: s("headline") || undefined,
    },
    code: kind === "card" ? readCode(raw.code) : {},
    asset: assetOf(raw.picture),
    lines: [...new Set([s("subtitle") ? second : "", s("balanceValue"), s("note")])].filter((x) => x && x !== name),
    steps: texts(raw.steps, MAX_STEPS, MAX_TEXT),
    step: whole(raw.step),
    done: raw.status === "done",
    fields: records(raw.fields, MAX_FIELDS).map((f, i) => ({
      id: String(i),
      label: clip(f.label, MAX_TEXT),
      value: clip(f.value, MAX_TEXT),
    })),
    deadline: whole(raw.deadline),
    inPopcan: raw.inPopcan === true,
  }
}

export function readWallet(raw: unknown): WalletCardData | undefined {
  if (!isRecord(raw) || !Array.isArray(raw.items)) return undefined
  const items = records(raw.items, MAX_ITEMS).flatMap((x) => readItem(x) ?? [])
  if (items.length === 0 && raw.items.length > 0) return undefined
  return {
    items: items.filter((x, i) => items.findIndex((y) => y.id === x.id) === i),
    total: Math.max(whole(raw.total), items.length),
    more: raw.more === true,
    saved: raw.saved === "added" || raw.saved === "updated" ? raw.saved : undefined,
    readAt: whole(raw.readAt),
    link: typeof raw.link === "string" ? raw.link : "",
    shop: isRecord(raw.shop)
      ? { title: clip(raw.shop.title, MAX_TEXT), category: clip(raw.shop.category, MAX_TEXT) }
      : undefined,
  }
}

/** In the panel a picture comes from its own server; in a client only from the answer. */
export function pictureOf(
  it: Pick<WalletCardItem, "asset">,
  images: Readonly<Record<string, string>> | undefined,
  panel: boolean,
): string | undefined {
  if (!it.asset) return undefined
  return panel ? `/media/${it.asset}` : picture(images?.[it.asset])
}

/** The loyalty cards of an answer as they are now: gone ones leave, the rest take today's words. */
export function renewed(raw: unknown, now: readonly WalletItem[]): { data: unknown; gone: boolean } {
  if (!isRecord(raw) || !Array.isArray(raw.items)) return { data: raw, gone: false }
  const live = new Map(now.map((it) => [it.id, it]))
  const before: unknown[] = raw.items
  const items = before.flatMap((x) => {
    if (!isRecord(x) || x.kind !== "card" || typeof x.id !== "string") return [x]
    const it = live.get(x.id)
    if (!it) return []
    const { title, app, subtitle, balance, unit, balanceValue, data } = it
    return [{ ...x, title, app, subtitle, balance, unit, balanceValue, tier: data.tier }]
  })
  const left = before.length - items.length
  return {
    data: left > 0 ? { ...raw, items, total: Math.max(whole(raw.total) - left, items.length) } : { ...raw, items },
    gone: left > 0 && items.length === 0,
  }
}

export const hasCards = (raw: unknown): boolean =>
  isRecord(raw) && Array.isArray(raw.items) && raw.items.some((x) => isRecord(x) && x.kind === "card")
