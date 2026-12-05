import { ChevronLeft, ChevronRight } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Sparkline } from "../backups/kpi-tile"
import { IconButton } from "../button"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Meter } from "../meter"
import { Skeleton } from "../skeleton"
import { formatCount, pageInfo } from "../data-display/table"
import { blockedShare, formatShare } from "./routing"
import { sanitizeFlowText } from "./traffic"

export interface DnsDomainCount {
  domain: string
  count: number
  blocked?: boolean
}

export interface DnsStatsLabels {
  queries: string
  blocked: (share: string) => string
  average: string
  meter: string
  meterValue: (share: string) => string
  trend: string
  resolver: string
  topDomains: string
  blockedTag: string
  emptyTitle: string
  emptyDescription: string
  range: (from: number, to: number, total: number) => string
  previousPage: string
  nextPage: string
  loading: string
}

export const defaultDnsStatsLabels: DnsStatsLabels = {
  queries: "queries",
  blocked: (share) => `blocked · ${share}%`,
  average: "average answer",
  meter: "Queries blocked",
  meterValue: (share) => `${share}% of queries blocked`,
  trend: "Queries over time",
  resolver: "Resolver",
  topDomains: "Top domains",
  blockedTag: "Blocked",
  emptyTitle: "No queries yet",
  emptyDescription: "Domains show up here once devices ask for them",
  range: (from, to, total) => `${from}–${to} of ${total}`,
  previousPage: "Previous page",
  nextPage: "Next page",
  loading: "Loading DNS stats",
}

export type DnsStatsState = "ready" | "loading" | "error"

export interface DnsStatsProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  title: string
  total: number
  blocked: number
  averageMs?: number
  trend?: readonly number[]
  resolverName: string
  resolverAddress?: string
  domains: readonly DnsDomainCount[]
  page: number
  pageSize?: number
  onPageChange: (page: number) => void
  maxDomains?: number
  state?: DnsStatsState
  error?: string
  onRetry?: () => void
  labels?: Partial<DnsStatsLabels>
}

function DnsStats({
  title,
  total,
  blocked,
  averageMs,
  trend,
  resolverName,
  resolverAddress,
  domains,
  page,
  pageSize = 10,
  onPageChange,
  maxDomains = 500,
  state = "ready",
  error,
  onRetry,
  labels: labelOverrides,
  className,
  ...props
}: DnsStatsProps) {
  const labels = { ...defaultDnsStatsLabels, ...labelOverrides }
  const headingId = useId()
  const share = blockedShare(total, blocked)
  const shareText = formatShare(share)
  const bounded = domains.slice(0, Math.max(0, Math.floor(maxDomains)))
  const info = pageInfo(page, pageSize, bounded.length)
  const pageItems = bounded.slice(Math.max(0, info.from - 1), info.to)
  const top = Math.max(1, ...bounded.map((d) => d.count))
  const stats: [string, string][] = [
    [formatCount(total), labels.queries],
    [formatCount(blocked), labels.blocked(shareText)],
  ]
  if (averageMs !== undefined) stats.push([`${formatCount(averageMs)} ms`, labels.average])

  return (
    <section
      data-slot="dns-stats"
      data-state={state}
      aria-labelledby={headingId}
      aria-busy={state === "loading" || undefined}
      className={cn("grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-3.5", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
        <h2 id={headingId} className="min-w-0 flex-1 truncate text-sm font-semibold" title={title}>
          {title}
        </h2>
        <span className="flex max-w-full min-w-0 items-baseline gap-1 text-xs text-muted-foreground">
          <span className="shrink-0">{labels.resolver}</span>
          <b className="min-w-0 truncate font-medium text-foreground" dir="auto" title={resolverName}>
            {resolverName}
          </b>
          {resolverAddress && (
            <span className="min-w-0 truncate font-mono" dir="ltr" title={resolverAddress}>
              {resolverAddress}
            </span>
          )}
        </span>
      </div>
      {state === "loading" ? (
        <div role="status" aria-label={labels.loading} className="grid gap-2">
          <Skeleton className="h-8 w-2/3" />
          <Skeleton />
          <Skeleton className="w-5/6" />
        </div>
      ) : state === "error" ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : (
        <>
          <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(7.5rem,1fr))] gap-3">
            {stats.map(([value, caption]) => (
              <div key={caption} className="grid min-w-0 gap-px">
                <span className="truncate text-2xl font-semibold tracking-tight tabular-nums">{value}</span>
                <span className="truncate text-xs text-muted-foreground" title={caption}>
                  {caption}
                </span>
              </div>
            ))}
          </div>
          {trend && trend.length > 1 && <Sparkline values={trend} label={labels.trend} tone="primary" />}
          <Meter
            value={share}
            label={labels.meter}
            valueText={labels.meterValue(shareText)}
            tone="agent"
            className="h-2 bg-ok-soft"
          />
          <div className="grid min-w-0 gap-1">
            <h3 className="text-2xs font-semibold text-muted-foreground">{labels.topDomains}</h3>
            {pageItems.length === 0 ? (
              <Empty title={labels.emptyTitle} description={labels.emptyDescription} className="py-3" />
            ) : (
              <ol aria-label={labels.topDomains} className="grid min-w-0">
                {pageItems.map((item) => {
                  const name = sanitizeFlowText(item.domain)
                  return (
                    <li
                      key={item.domain}
                      data-slot="dns-stats-domain"
                      data-blocked={item.blocked || undefined}
                      className="relative flex min-h-7 min-w-0 items-center gap-2 px-1.5"
                    >
                      <span
                        aria-hidden
                        className={cn(
                          "absolute inset-y-1 start-0 rounded-sm",
                          item.blocked ? "bg-danger/10" : "bg-primary/8",
                        )}
                        style={{ width: `${Math.max(2, (item.count / top) * 100)}%` }}
                      />
                      <span className="relative min-w-0 flex-1 truncate font-mono text-xs" dir="ltr" title={name}>
                        {name}
                      </span>
                      {item.blocked && (
                        <span className="relative shrink-0 text-2xs font-medium text-danger">{labels.blockedTag}</span>
                      )}
                      <span className="relative shrink-0 text-xs text-muted-foreground tabular-nums">
                        {formatCount(item.count)}
                      </span>
                    </li>
                  )
                })}
              </ol>
            )}
            {info.pageCount > 1 && (
              <div data-slot="dns-stats-pager" className="flex min-w-0 items-center gap-2">
                <p aria-live="polite" className="min-w-0 flex-1 truncate text-xs text-muted-foreground tabular-nums">
                  {labels.range(info.from, info.to, info.total)}
                </p>
                <IconButton
                  size="sm"
                  label={labels.previousPage}
                  aria-disabled={!info.hasPrevious || undefined}
                  onClick={() => info.hasPrevious && onPageChange(info.page - 1)}
                >
                  <ChevronLeft aria-hidden className="rtl:rotate-180" />
                </IconButton>
                <IconButton
                  size="sm"
                  label={labels.nextPage}
                  aria-disabled={!info.hasNext || undefined}
                  onClick={() => info.hasNext && onPageChange(info.page + 1)}
                >
                  <ChevronRight aria-hidden className="rtl:rotate-180" />
                </IconButton>
              </div>
            )}
          </div>
        </>
      )}
    </section>
  )
}

export { DnsStats }
