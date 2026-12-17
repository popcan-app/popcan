import { Star } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { shortText } from "./store-content"

export interface StoreFactValues {
  rating?: number
  ratings?: string
  downloads?: string
  size?: string
  updated?: string
  age?: string
  ads?: boolean
  purchases?: boolean
  licence?: string
  since?: string
  android?: string
}

export interface StoreFactsLabels {
  label: string
  ratings: (count: string) => string
  rating: string
  downloads: string
  size: string
  updated: string
  age: string
  ads: string
  noAds: string
  purchases: string
  noPurchases: string
  inside: string
  licence: string
  since: string
  android: string
}

export const storeFactsLabels: StoreFactsLabels = {
  label: "About this app",
  ratings: (count) => `${count} ratings`,
  rating: "Rating",
  downloads: "Downloads",
  size: "Size",
  updated: "Updated",
  age: "Age",
  ads: "Ads",
  noAds: "No ads",
  purchases: "Has things to buy",
  noPurchases: "Nothing to buy",
  inside: "In the app",
  licence: "Licence",
  since: "In the store since",
  android: "Android it needs",
}

export interface StoreFact {
  id: string
  value: ReactNode
  label: string
}

export function formatRating(rating: number | undefined): string | null {
  if (rating === undefined || !Number.isFinite(rating) || rating <= 0) return null
  return Math.min(5, rating).toFixed(1)
}

export function storeFacts(values: StoreFactValues, labels: StoreFactsLabels): StoreFact[] {
  const out: StoreFact[] = []
  const add = (id: string, value: string | undefined, label: string) => {
    const text = shortText(value, 80)
    if (text) out.push({ id, value: text, label })
  }
  const rating = formatRating(values.rating)
  const ratings = shortText(values.ratings, 40)
  if (rating) {
    out.push({
      id: "rating",
      value: (
        <>
          {rating}
          <Star aria-hidden className="size-3.5 fill-warn stroke-warn" />
        </>
      ),
      label: ratings ? labels.ratings(ratings) : labels.rating,
    })
  }
  add("downloads", values.downloads, labels.downloads)
  add("size", values.size, labels.size)
  add("updated", values.updated, labels.updated)
  add("age", values.age, labels.age)
  const purchases =
    values.purchases === undefined ? undefined : values.purchases ? labels.purchases : labels.noPurchases
  if (values.ads !== undefined) add("ads", values.ads ? labels.ads : labels.noAds, purchases ?? labels.inside)
  else add("purchases", purchases, labels.inside)
  add("licence", values.licence, labels.licence)
  add("since", values.since, labels.since)
  add("android", values.android, labels.android)
  return out
}

export interface StoreFactsProps extends Omit<ComponentProps<"dl">, "children"> {
  facts: StoreFactValues
  labels?: Partial<StoreFactsLabels>
}

function StoreFacts({ facts, labels: labelOverrides, className, ...props }: StoreFactsProps) {
  const labels = { ...storeFactsLabels, ...labelOverrides }
  const shown = storeFacts(facts, labels)
  if (shown.length === 0) return null
  return (
    <dl
      data-slot="store-facts"
      aria-label={labels.label}
      className={cn(
        "grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(6.5rem,45%),1fr))] gap-y-3 border-y border-border py-3",
        className,
      )}
      {...props}
    >
      {shown.map((fact) => (
        <div
          key={fact.id}
          data-slot="store-fact"
          className="flex min-w-0 flex-col-reverse justify-end border-s border-border px-3"
        >
          <dt className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{fact.label}</dt>
          <dd
            className="flex min-w-0 items-center gap-1 text-base font-semibold tabular-nums [overflow-wrap:anywhere]"
            dir="auto"
          >
            {fact.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

export { StoreFacts }
