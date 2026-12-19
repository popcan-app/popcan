import { ArrowLeft, ArrowUpRight, CircleCheck, Info, TriangleExclamationPoint } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Callout } from "../callout"
import { plainBody, previewText } from "../comms/comms-format"
import { Tag } from "../tag"
import type { NewsTag } from "./news-card"
import { linkTarget, safeHref, type NewsBlock } from "./portal-format"

export interface NewsArticleProps extends Omit<ComponentProps<"article">, "title" | "children"> {
  title: string
  date: string
  dateTime?: string
  tag?: NewsTag
  blocks: readonly NewsBlock[]
  maxBlocks?: number
  onBack?: () => void
  backLabel?: string
  truncatedLabel?: string
  actions?: ReactNode
}

export interface NewsArticleLabels {
  backLabel: string
}

export const newsArticleLabels: NewsArticleLabels = {
  backLabel: "Back",
}

const noteIcons = {
  info: <Info />,
  warn: <TriangleExclamationPoint />,
  success: <CircleCheck />,
}

function text(value: string, max = 20_000): string {
  return plainBody(value, max).text
}

function keyed<T>(items: readonly T[], prefix: string): { key: string; item: T }[] {
  const out: { key: string; item: T }[] = []
  for (const item of items) out.push({ key: `${prefix}${out.length}`, item })
  return out
}

function Block({ block }: { block: NewsBlock }) {
  switch (block.type) {
    case "heading":
      return (
        <h3 dir="auto" className="min-w-0 pt-1 text-base font-semibold [overflow-wrap:anywhere]">
          {previewText(block.text, 200)}
        </h3>
      )
    case "paragraph":
      return (
        <p dir="auto" className="min-w-0 text-sm leading-relaxed whitespace-pre-line [overflow-wrap:anywhere]">
          {text(block.text)}
        </p>
      )
    case "list": {
      const items = block.items.slice(0, 100)
      const List = block.ordered ? "ol" : "ul"
      return (
        <List
          className={cn(
            "grid min-w-0 gap-1 ps-5 text-sm leading-relaxed [overflow-wrap:anywhere]",
            block.ordered ? "list-decimal" : "list-disc",
          )}
        >
          {keyed(items, "i").map(({ key, item }) => (
            <li key={key} dir="auto" className="min-w-0">
              {previewText(item, 1000)}
            </li>
          ))}
        </List>
      )
    }
    case "code":
      return (
        <pre
          dir="ltr"
          className="min-w-0 overflow-x-auto rounded-lg bg-surface-2 px-3 py-2 font-mono text-xs leading-relaxed"
        >
          <code>{text(block.text, 10_000)}</code>
        </pre>
      )
    case "note": {
      const tone = block.tone ?? "info"
      return (
        <Callout tone={tone} icon={noteIcons[tone]} title={block.title ? previewText(block.title, 200) : undefined}>
          <span className="whitespace-pre-line">{text(block.text, 4000)}</span>
        </Callout>
      )
    }
    case "link": {
      const href = safeHref(block.href)
      const label = previewText(block.label, 200)
      if (!href) return <p className="min-w-0 text-sm text-muted-foreground">{label}</p>
      return (
        <p className="min-w-0">
          <a
            href={href}
            {...linkTarget(href)}
            dir="auto"
            className="inline-flex max-w-full min-w-0 items-center gap-1 rounded-sm text-sm font-medium text-primary underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring [&_svg]:size-3.5 [&_svg]:shrink-0"
          >
            <span className="min-w-0 truncate" title={label}>
              {label}
            </span>
            <ArrowUpRight aria-hidden className="rtl:-scale-x-100" />
          </a>
        </p>
      )
    }
    default:
      return null
  }
}

function NewsArticle({
  title,
  date,
  dateTime,
  tag,
  blocks,
  maxBlocks = 200,
  onBack,
  backLabel = newsArticleLabels.backLabel,
  truncatedLabel,
  actions,
  className,
  ...props
}: NewsArticleProps) {
  const headingId = useId()
  const cap = Math.max(0, Math.floor(maxBlocks))
  const shown = blocks.slice(0, cap)
  const cut = blocks.length > shown.length
  return (
    <article
      data-slot="news-article"
      aria-labelledby={headingId}
      className={cn("grid min-w-0 content-start gap-3", className)}
      {...props}
    >
      {(onBack || actions) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {onBack && (
            <Button size="sm" variant="ghost" onClick={onBack} className="-ms-2">
              <ArrowLeft aria-hidden className="rtl:rotate-180" />
              {backLabel}
            </Button>
          )}
          {actions && <div className="ms-auto flex min-w-0 flex-wrap items-center gap-1.5">{actions}</div>}
        </div>
      )}
      <header className="grid min-w-0 gap-1">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          <time dateTime={dateTime} className="tabular-nums">
            {date}
          </time>
          {tag && (
            <Tag size="sm" tone={tag.tone}>
              <span className="min-w-0 truncate" title={tag.label}>
                {tag.label}
              </span>
            </Tag>
          )}
        </div>
        <h2
          id={headingId}
          dir="auto"
          className="min-w-0 text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
        >
          {previewText(title, 200)}
        </h2>
      </header>
      <div data-slot="news-article-body" className="grid min-w-0 gap-3">
        {keyed(shown, "b").map(({ key, item }) => (
          <Block key={key} block={item} />
        ))}
      </div>
      {cut && truncatedLabel && <p className="text-xs text-muted-foreground">{truncatedLabel}</p>}
    </article>
  )
}

export { NewsArticle }
