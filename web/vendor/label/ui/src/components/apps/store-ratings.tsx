import { Star } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { previewText } from "../comms/comms-format"
import { LoadMore, type LoadMoreProps } from "../comms/load-more"
import { formatRating } from "./store-facts"
import { StoreText, type StoreTextLabels } from "./store-text"

export interface StarRatingLabels {
  label: (rating: string) => string
}

export const starRatingLabels: StarRatingLabels = {
  label: (rating) => `${rating} of 5`,
}

export interface StarRatingProps extends Omit<ComponentProps<"span">, "children"> {
  value: number
  size?: "sm" | "md"
  labels?: Partial<StarRatingLabels>
}

const stars = [1, 2, 3, 4, 5] as const

function StarRating({ value, size = "md", labels: labelOverrides, className, ...props }: StarRatingProps) {
  const labels = { ...starRatingLabels, ...labelOverrides }
  const shown = Number.isFinite(value) ? Math.min(5, Math.max(0, value)) : 0
  const text = Number.isInteger(shown) ? String(shown) : shown.toFixed(1)
  return (
    <span
      data-slot="star-rating"
      role="img"
      aria-label={labels.label(text)}
      className={cn("inline-flex shrink-0 gap-px", size === "sm" ? "[&_svg]:size-3" : "[&_svg]:size-3.5", className)}
      {...props}
    >
      {stars.map((star) => (
        <Star
          key={star}
          aria-hidden
          data-filled={star <= Math.round(shown) || undefined}
          className="fill-border stroke-none data-filled:fill-warn"
        />
      ))}
    </span>
  )
}

export function ratingShares(bars: readonly number[]): number[] {
  const safe = [0, 1, 2, 3, 4].map((index) => {
    const value = bars[index] ?? 0
    return Number.isFinite(value) && value > 0 ? value : 0
  })
  const sum = safe.reduce((total, value) => total + value, 0)
  return sum > 0 ? safe.map((value) => Math.round((value / sum) * 100)) : safe
}

export interface RatingSummaryLabels {
  ratings: (count: string) => string
  share: (count: number, percent: number) => string
  label: string
}

export const ratingSummaryLabels: RatingSummaryLabels = {
  ratings: (count) => `${count} ratings`,
  share: (count, percent) => `${count} stars: ${percent}%`,
  label: "How people rated it",
}

export interface RatingSummaryProps extends Omit<ComponentProps<"div">, "children"> {
  rating: number
  ratings?: string
  bars?: readonly number[]
  labels?: Partial<RatingSummaryLabels>
  starLabels?: Partial<StarRatingLabels>
}

function RatingSummary({
  rating,
  ratings,
  bars,
  labels: labelOverrides,
  starLabels,
  className,
  ...props
}: RatingSummaryProps) {
  const labels = { ...ratingSummaryLabels, ...labelOverrides }
  const shown = formatRating(rating)
  if (!shown) return null
  return (
    <div
      data-slot="rating-summary"
      className={cn("flex min-w-0 flex-wrap items-center gap-x-6 gap-y-3", className)}
      {...props}
    >
      <div className="grid shrink-0 justify-items-start gap-1">
        <span className="text-5xl leading-none font-semibold tracking-tighter tabular-nums">{shown}</span>
        <StarRating value={rating} labels={starLabels} />
        {ratings && <span className="text-xs text-muted-foreground tabular-nums">{labels.ratings(ratings)}</span>}
      </div>
      {bars && bars.length > 0 && (
        <ul aria-label={labels.label} className="grid min-w-0 flex-1 basis-40 gap-1.5">
          {ratingShares(bars).map((share, index) => (
            <li key={stars[index]} className="flex min-w-0 items-center gap-2.5 text-xs text-muted-foreground">
              <span className="sr-only">{labels.share(5 - index, share)}</span>
              <span aria-hidden className="w-2 shrink-0 tabular-nums">
                {5 - index}
              </span>
              <span aria-hidden className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
                <span className="block h-full rounded-full bg-warn" style={{ width: `${share}%` }} />
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export interface StoreReview {
  id: string
  author: string
  rating?: number
  date?: string
  text: string
  version?: string
  reply?: { author: string; text: string; date?: string }
}

export interface ReviewListProps extends Omit<ComponentProps<"div">, "children"> {
  reviews: readonly StoreReview[]
  more?: LoadMoreProps
  textLabels?: Partial<StoreTextLabels>
  starLabels?: Partial<StarRatingLabels>
}

function ReviewList({ reviews, more, textLabels, starLabels, className, ...props }: ReviewListProps) {
  return (
    <div data-slot="review-list" className={cn("grid min-w-0 gap-1", className)} {...props}>
      {reviews.length > 0 && (
        <ul className="grid min-w-0 divide-y divide-border">
          {reviews.map((review) => (
            <li key={review.id} data-slot="store-review" className="grid min-w-0 gap-1.5 py-3.5">
              <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 text-xs text-muted-foreground">
                <span className="max-w-full min-w-0 truncate text-sm font-semibold text-foreground" dir="auto">
                  {previewText(review.author, 80)}
                </span>
                {review.rating !== undefined && <StarRating value={review.rating} size="sm" labels={starLabels} />}
                {review.date && <span className="tabular-nums">{review.date}</span>}
                {review.version && (
                  <span className="max-w-32 min-w-0 truncate tabular-nums">{previewText(review.version, 40)}</span>
                )}
              </div>
              <StoreText content={review.text} limit={320} labels={textLabels} className="*:first:text-sm" />
              {review.reply && (
                <div data-slot="store-review-reply" className="mt-1 grid min-w-0 gap-1 rounded-lg bg-muted px-3 py-2.5">
                  <p className="flex min-w-0 flex-wrap gap-x-2 text-xs font-semibold">
                    <bdi className="min-w-0 [overflow-wrap:anywhere]">{previewText(review.reply.author, 80)}</bdi>
                    {review.reply.date && (
                      <span className="font-normal text-muted-foreground">{review.reply.date}</span>
                    )}
                  </p>
                  <StoreText content={review.reply.text} limit={240} labels={textLabels} className="*:first:text-sm" />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {more && <LoadMore {...more} />}
    </div>
  )
}

export { RatingSummary, ReviewList, StarRating }
