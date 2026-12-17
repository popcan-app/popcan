import type { LoyaltyCard } from "@popcan/ui"
import type { WalletCode } from "../api/api.gen"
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

export interface WalletCardItem {
  id: string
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
    asset: ASSET.exec(s("picture"))?.[1] ?? "",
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
