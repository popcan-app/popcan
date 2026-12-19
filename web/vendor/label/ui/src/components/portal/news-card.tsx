import { ArrowUpRight } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { previewText } from "../comms/comms-format"
import { Tag, type TagProps } from "../tag"
import { linkTarget, safeHref } from "./portal-format"

export interface NewsTag {
  label: string
  tone?: TagProps["tone"]
}

export interface NewsItem {
  id: string
  title: string
  date: string
  dateTime?: string
  tag?: NewsTag
  summary?: string
  href?: string
  isNew?: boolean
  unread?: boolean
}

export interface NewsCardLabels {
  readMore: string
  newMarker: string
  unread: string
}

export const newsCardLabels: NewsCardLabels = {
  readMore: "Read more",
  newMarker: "New",
  unread: "Unread",
}

export interface NewsCardProps extends Omit<ComponentProps<"article">, "title" | "onSelect">, Omit<NewsItem, "id"> {
  headingAs?: "h2" | "h3" | "h4"
  onOpen?: () => void
  selected?: boolean
  labels?: Partial<NewsCardLabels>
}

function NewsCard({
  title,
  date,
  dateTime,
  tag,
  summary,
  href,
  isNew = false,
  unread = false,
  onOpen,
  selected = false,
  labels: labelOverrides,
  headingAs: Heading = "h3",
  className,
  ...props
}: NewsCardProps) {
  const labels = { ...newsCardLabels, ...labelOverrides }
  const shownTitle = previewText(title, 200)
  const shownSummary = summary ? previewText(summary, 600) : ""
  const link = safeHref(href)
  return (
    <article
      data-slot="news-card"
      data-unread={unread || undefined}
      data-selected={selected || undefined}
      aria-current={selected ? "true" : undefined}
      className={cn(
        "grid min-w-0 content-start gap-1.5 rounded-lg border border-border bg-surface px-3.5 py-3 data-selected:border-primary/45 data-unread:bg-[color-mix(in_oklab,var(--color-primary)_4%,var(--color-surface))]",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-2xs text-muted-foreground">
        {unread && <span aria-hidden className="size-1.75 shrink-0 rounded-full bg-primary" title={labels.unread} />}
        {unread && <span className="sr-only">{labels.unread}</span>}
        <time dateTime={dateTime} className="shrink-0 tabular-nums">
          {date}
        </time>
        {tag && (
          <Tag size="sm" tone={tag.tone}>
            <span className="min-w-0 truncate" title={tag.label}>
              {tag.label}
            </span>
          </Tag>
        )}
        {isNew && (
          <Tag data-slot="news-card-new" size="sm" tone="primary" shape="pill">
            {labels.newMarker}
          </Tag>
        )}
      </div>
      <Heading
        dir="auto"
        className={cn(
          "min-w-0 text-sm leading-snug [overflow-wrap:anywhere]",
          unread ? "font-semibold" : "font-medium",
        )}
      >
        {onOpen ? (
          <button
            type="button"
            onClick={onOpen}
            className="rounded-sm text-start outline-hidden not-disabled:hover:underline focus-visible:outline-2 focus-visible:outline-ring"
          >
            {shownTitle}
          </button>
        ) : (
          shownTitle
        )}
      </Heading>
      {shownSummary && (
        <p dir="auto" className="line-clamp-3 min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {shownSummary}
        </p>
      )}
      {link && (
        <div className="flex min-w-0">
          <Button asChild size="sm" variant="ghost" className="-ms-2">
            <a href={link} {...linkTarget(link)} aria-label={`${labels.readMore}: ${shownTitle}`}>
              {labels.readMore}
              <ArrowUpRight aria-hidden className="rtl:-scale-x-100" />
            </a>
          </Button>
        </div>
      )}
    </article>
  )
}

export { NewsCard }
