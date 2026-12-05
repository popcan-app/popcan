import type { HostingPlan, ProviderPromo } from "@popcan/ui"
import type { LinkHostingPlan, LinkHostingProvider } from "../api/api.gen"
import { assetSrc, humanize, money } from "./link-model"

export type HostingSort = "popular" | "price"

export function isHostingSort(v: string): v is HostingSort {
  return v === "popular" || v === "price"
}

const FEATURED = new Set(["featured", "recommended", "best"])

export interface HostingText {
  badge: (slug: string) => string
  cpu: (n: number) => string
  size: (gb: number) => string
  disk: (gb: number, kind: string) => string
  perHour: (price: string) => string
  perYear: (price: string) => string
  promo: string
  offer: string
}

export interface ProviderView {
  id: string
  name: string
  description: string
  logo?: string
  regions: string[]
  badge?: string
  promo?: ProviderPromo
  href?: string
  plans: HostingPlan[]
}

const MAX_NAME = 120
const MAX_PROMO_TITLE = 160
const MAX_PROMO_TEXT = 1000

function clip(s: string | undefined, max: number): string {
  return Array.from((s ?? "").trim())
    .slice(0, max)
    .join("")
}

function label(name: string | undefined, fallback: string): string {
  const n = clip(name, MAX_NAME)
  return n && n !== fallback ? n : humanize(fallback)
}

export function promoView(p: LinkHostingProvider, text: HostingText): ProviderPromo | undefined {
  const title = clip(p.promoTitle, MAX_PROMO_TITLE)
  const body = clip(p.promoText, MAX_PROMO_TEXT)
  const code = p.promoCode || undefined
  if (!title && !body && !code) return undefined
  return { title: title || (code ? text.promo : text.offer), text: body || undefined, code }
}

function gb(mb: number): number {
  return Math.round((mb / 1024) * 10) / 10
}

export function planView(p: LinkHostingPlan, locale: string, text: HostingText): HostingPlan {
  const price = money(p.priceMinor, p.currency, locale)
  return {
    id: p.id,
    name: label(p.name, p.id),
    cpu: text.cpu(p.cpu),
    memory: text.size(gb(p.ramMb)),
    disk: text.disk(p.diskGb, p.diskKind),
    region: p.location,
    price: p.period === "hour" ? text.perHour(price) : p.period === "year" ? text.perYear(price) : price,
    href: p.href,
    featured: p.badges.some((b) => FEATURED.has(b)) || undefined,
  }
}

export function providerView(p: LinkHostingProvider, locale: string, text: HostingText): ProviderView {
  const regions = p.locations.length > 0 ? p.locations : p.region ? [p.region] : []
  const badge = p.badges[0]
  return {
    id: p.slug,
    name: label(p.name, p.slug),
    description: p.description,
    logo: assetSrc(p.logo),
    regions,
    badge: badge ? text.badge(badge) : undefined,
    promo: promoView(p, text),
    href: p.href,
    plans: p.plans.map((pl) => planView(pl, locale, text)),
  }
}

export function planCount(providers: readonly { plans: readonly unknown[] }[]): number {
  return providers.reduce((n, p) => n + p.plans.length, 0)
}
