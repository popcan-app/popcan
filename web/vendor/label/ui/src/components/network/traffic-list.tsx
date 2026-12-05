import { ChevronLeft, ChevronRight, Search, X } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Chip } from "../tag"
import { formatBytes } from "../data-display/files"
import { pageInfo } from "../data-display/table"
import { Empty } from "../empty"
import { Input } from "../input"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import {
  filterFlows,
  formatFlowTime,
  formatFlowDuration,
  httpMethods,
  isFilterActive,
  emptyTrafficFilter,
  sanitizeFlowText,
  httpStatusClassOf,
  httpStatusTextClass,
  toggleFilterValue,
  type HttpStatusClass,
  type TrafficFilter,
  type TrafficFlow,
} from "./traffic"

export interface TrafficListLabels {
  list: string
  hostFilter: string
  methodFilter: string
  statusFilter: string
  clearFilters: string
  method: string
  request: string
  status: string
  size: string
  duration: string
  time: string
  pending: string
  failed: string
  previousPage: string
  nextPage: string
  emptyTitle: string
  emptyDescription: string
  noMatchTitle: string
  errorTitle: string
  statusClass: Record<HttpStatusClass, string>
  range: (from: number, to: number, total: number) => string
}

export const defaultTrafficListLabels: TrafficListLabels = {
  list: "Requests",
  hostFilter: "Filter by host",
  methodFilter: "Method",
  statusFilter: "Status",
  clearFilters: "Clear filters",
  method: "Method",
  request: "Request",
  status: "Status",
  size: "Size",
  duration: "Time taken",
  time: "Started",
  pending: "Waiting",
  failed: "Failed",
  previousPage: "Previous page",
  nextPage: "Next page",
  emptyTitle: "No requests yet",
  emptyDescription: "Requests the device makes show up here",
  noMatchTitle: "No requests match the filters",
  errorTitle: "Couldn't load requests",
  statusClass: {
    pending: "Waiting",
    failed: "Failed",
    info: "1xx",
    success: "2xx",
    redirect: "3xx",
    client: "4xx",
    server: "5xx",
  },
  range: (from, to, total) => (total === 0 ? "No requests" : `${from}–${to} of ${total}`),
}

export interface TrafficListProps extends Omit<ComponentProps<"div">, "onSelect" | "children"> {
  flows: readonly TrafficFlow[]
  filter?: TrafficFilter
  onFilterChange?: (filter: TrafficFilter) => void
  page: number
  pageSize?: number
  onPageChange: (page: number) => void
  selectedId?: string | null
  onSelect?: (id: string) => void
  loading?: boolean
  error?: ReactNode
  onRetry?: () => void
  methods?: readonly string[]
  statusFilters?: readonly HttpStatusClass[]
  offsetMinutes?: number
  labels?: Partial<TrafficListLabels>
}

const columns = "grid-cols-[3.5rem_minmax(0,1fr)_auto] @lg:grid-cols-[3.5rem_minmax(0,1fr)_3.5rem_4.5rem_4.5rem_4.5rem]"

const searchIcon = <Search aria-hidden />

const defaultStatusFilters: readonly HttpStatusClass[] = ["success", "redirect", "client", "server", "failed"]

function statusText(flow: TrafficFlow, labels: TrafficListLabels): string {
  const kind = httpStatusClassOf(flow.status, flow.failed)
  if (kind === "failed" && (flow.failed || flow.status === null)) return labels.failed
  if (kind === "pending") return labels.pending
  return String(flow.status)
}

function TrafficList({
  flows,
  filter = emptyTrafficFilter,
  onFilterChange,
  page,
  pageSize = 50,
  onPageChange,
  selectedId = null,
  onSelect,
  loading = false,
  error,
  onRetry,
  methods = httpMethods,
  statusFilters = defaultStatusFilters,
  offsetMinutes = 0,
  labels: labelOverrides,
  className,
  ...props
}: TrafficListProps) {
  const labels = { ...defaultTrafficListLabels, ...labelOverrides }
  const visible = filterFlows(flows, filter)
  const info = pageInfo(page, pageSize, visible.length)
  const shown = visible.slice(info.from === 0 ? 0 : info.from - 1, info.to)
  const filtering = isFilterActive(filter)
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const update = (patch: Partial<TrafficFilter>) => onFilterChange?.({ ...filter, ...patch })

  let body: ReactNode
  if (hasError) {
    body = <LoadError title={labels.errorTitle} description={error === true ? undefined : error} onRetry={onRetry} />
  } else if (loading && flows.length === 0) {
    body = (
      <div data-slot="traffic-list-loading" aria-busy className="grid gap-2 p-2">
        {Array.from({ length: Math.min(8, Math.max(1, pageSize)) }, (_, index) => (
          <Skeleton key={index} className="h-6" />
        ))}
      </div>
    )
  } else if (flows.length === 0) {
    body = <Empty title={labels.emptyTitle} description={labels.emptyDescription} />
  } else if (visible.length === 0) {
    body = (
      <Empty title={labels.noMatchTitle}>
        {onFilterChange && (
          <div className="mt-2 flex max-w-full justify-center">
            <Button size="sm" onClick={() => onFilterChange(emptyTrafficFilter)}>
              {labels.clearFilters}
            </Button>
          </div>
        )}
      </Empty>
    )
  } else {
    body = (
      <ul data-slot="traffic-list-rows" aria-label={labels.list} className="grid min-w-0">
        {shown.map((flow) => {
          const kind = httpStatusClassOf(flow.status, flow.failed)
          const host = sanitizeFlowText(flow.host)
          const path = sanitizeFlowText(flow.path)
          const method = sanitizeFlowText(flow.method)
          const selected = flow.id === selectedId
          return (
            <li key={flow.id} className="min-w-0 border-b border-border last:border-b-0">
              <button
                type="button"
                data-slot="traffic-list-row"
                data-status={kind}
                aria-current={selected || undefined}
                onClick={() => onSelect?.(flow.id)}
                className={cn(
                  "grid w-full min-w-0 items-center gap-x-3 px-2 py-1.5 text-start text-xs outline-none",
                  "focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset not-disabled:hover:bg-hover aria-current:bg-selected",
                  columns,
                )}
              >
                <span className="min-w-0 truncate font-mono font-medium" title={method}>
                  {method}
                </span>
                <span className="flex min-w-0 items-baseline gap-1">
                  <span className="max-w-[60%] min-w-0 shrink-0 truncate font-medium" dir="auto" title={host}>
                    {host}
                  </span>
                  <span className="min-w-0 truncate font-mono text-muted-foreground" dir="auto" title={path}>
                    {path}
                  </span>
                </span>
                <span
                  data-slot="traffic-list-status"
                  className={cn("min-w-0 truncate text-end font-medium tabular-nums", httpStatusTextClass[kind])}
                >
                  {statusText(flow, labels)}
                </span>
                <span className="hidden min-w-0 truncate text-end text-muted-foreground tabular-nums @lg:block">
                  {flow.size === null ? "—" : formatBytes(flow.size)}
                </span>
                <span className="hidden min-w-0 truncate text-end text-muted-foreground tabular-nums @lg:block">
                  {formatFlowDuration(flow.durationMs)}
                </span>
                <span className="hidden min-w-0 truncate text-end text-muted-foreground tabular-nums @lg:block">
                  {formatFlowTime(flow.startedAt, offsetMinutes)}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    )
  }

  return (
    <div data-slot="traffic-list" className={cn("@container grid min-w-0 gap-2", className)} {...props}>
      {onFilterChange && (
        <div data-slot="traffic-list-filters" className="grid min-w-0 gap-2">
          <Input
            type="search"
            value={filter.host}
            onChange={(event) => update({ host: event.currentTarget.value })}
            aria-label={labels.hostFilter}
            placeholder={labels.hostFilter}
            maxLength={256}
            start={searchIcon}
          />
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <div role="group" aria-label={labels.methodFilter} className="flex min-w-0 flex-wrap gap-1">
              {methods.map((method) => (
                <Chip
                  key={method}
                  pressed={filter.methods.includes(method)}
                  onClick={() => update({ methods: toggleFilterValue(filter.methods, method) })}
                  className="font-mono"
                >
                  {method}
                </Chip>
              ))}
            </div>
            <div role="group" aria-label={labels.statusFilter} className="flex min-w-0 flex-wrap gap-1">
              {statusFilters.map((kind) => (
                <Chip
                  key={kind}
                  pressed={filter.statuses.includes(kind)}
                  onClick={() => update({ statuses: toggleFilterValue(filter.statuses, kind) })}
                >
                  {labels.statusClass[kind]}
                </Chip>
              ))}
            </div>
            {filtering && (
              <Button size="sm" variant="quiet" onClick={() => onFilterChange(emptyTrafficFilter)}>
                <X aria-hidden />
                {labels.clearFilters}
              </Button>
            )}
          </div>
        </div>
      )}
      <div className="min-w-0 overflow-hidden rounded-lg border border-border bg-surface">
        <div
          aria-hidden
          className={cn(
            "grid min-w-0 gap-x-3 border-b border-border px-2 py-1 text-2xs font-semibold text-muted-foreground",
            columns,
          )}
        >
          <span className="truncate">{labels.method}</span>
          <span className="truncate">{labels.request}</span>
          <span className="truncate text-end">{labels.status}</span>
          <span className="hidden truncate text-end @lg:block">{labels.size}</span>
          <span className="hidden truncate text-end @lg:block">{labels.duration}</span>
          <span className="hidden truncate text-end @lg:block">{labels.time}</span>
        </div>
        {body}
      </div>
      <div data-slot="traffic-list-footer" className="flex min-w-0 flex-wrap items-center gap-2">
        <p aria-live="polite" className="min-w-0 flex-1 truncate text-xs text-muted-foreground tabular-nums">
          {hasError ? "" : labels.range(info.from, info.to, info.total)}
        </p>
        <IconButton
          size="sm"
          label={labels.previousPage}
          disabled={!info.hasPrevious}
          onClick={() => onPageChange(info.page - 1)}
        >
          <ChevronLeft aria-hidden className="rtl:rotate-180" />
        </IconButton>
        <IconButton
          size="sm"
          label={labels.nextPage}
          disabled={!info.hasNext}
          onClick={() => onPageChange(info.page + 1)}
        >
          <ChevronRight aria-hidden className="rtl:rotate-180" />
        </IconButton>
      </div>
    </div>
  )
}

export { TrafficList }
