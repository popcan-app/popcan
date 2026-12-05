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

function gb(mb: number): number {
  return Math.round((mb / 1024) * 10) / 10
}

export function planView(p: LinkHostingPlan, locale: string, text: HostingText): HostingPlan {
  const price = money(p.priceMinor, p.currency, locale)
  return {
    id: p.id,
    name: humanize(p.id),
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
    name: humanize(p.slug),
    description: p.description,
    logo: assetSrc(p.logo),
    regions,
    badge: badge ? text.badge(badge) : undefined,
    promo: p.promoCode ? { title: text.promo, code: p.promoCode } : undefined,
    href: p.href,
    plans: p.plans.map((pl) => planView(pl, locale, text)),
  }
}

export function planCount(providers: readonly { plans: readonly unknown[] }[]): number {
  return providers.reduce((n, p) => n + p.plans.length, 0)
}
