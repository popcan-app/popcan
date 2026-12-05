import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { isSensitiveHeader, sensitiveHeaders, sortHeaders, type HeaderEntry } from "./headers"

export interface HeadersViewerLabels {
  empty: string
  hiddenLabel: string
  moreLabel: (count: number) => string
}

export const headersViewerLabels: HeadersViewerLabels = {
  empty: "No headers",
  hiddenLabel: "Hidden",
  moreLabel: (count) => (count === 1 ? "1 more header" : `${count} more headers`),
}

export interface HeadersViewerProps extends Omit<ComponentProps<"div">, "children"> {
  headers: readonly HeaderEntry[]
  sorted?: boolean
  maxItems?: number
  sensitive?: readonly string[]
  revealSensitive?: boolean
  empty?: ReactNode
  hiddenLabel?: string
  moreLabel?: (count: number) => string
}

function HeadersViewer({
  headers,
  sorted = true,
  maxItems = 200,
  sensitive = sensitiveHeaders,
  revealSensitive = false,
  empty = headersViewerLabels.empty,
  hiddenLabel = headersViewerLabels.hiddenLabel,
  moreLabel = headersViewerLabels.moreLabel,
  className,
  ...props
}: HeadersViewerProps) {
  const ordered = sorted ? sortHeaders(headers) : headers
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const shown = ordered.slice(0, cap)
  const rows = shown.map((header, position) => ({ header, position }))
  const hidden = ordered.length - shown.length

  return (
    <div data-slot="headers-viewer" className={cn("@container min-w-0", className)} {...props}>
      {headers.length === 0 && (
        <p data-slot="headers-viewer-empty" className="min-w-0 text-sm text-muted-foreground">
          {empty}
        </p>
      )}
      <dl
        data-slot="headers-viewer-list"
        className="grid min-w-0 grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-4 font-mono text-xs/5 empty:hidden @max-xs:grid-cols-1"
      >
        {rows.map(({ header, position }) => {
          const masked = !revealSensitive && isSensitiveHeader(header.name, sensitive)
          return (
            <div
              key={position}
              data-slot="headers-viewer-row"
              className="col-span-full grid min-w-0 grid-cols-subgrid border-b border-border py-1 last:border-b-0"
            >
              <dt className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                {header.name}
              </dt>
              <dd className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                {masked ? (
                  <span data-slot="headers-viewer-hidden" className="font-sans text-muted-foreground italic">
                    {hiddenLabel}
                  </span>
                ) : (
                  header.value
                )}
              </dd>
            </div>
          )
        })}
      </dl>
      {hidden > 0 && (
        <p data-slot="headers-viewer-more" className="pt-1 text-xs text-muted-foreground tabular-nums">
          {moreLabel(hidden)}
        </p>
      )}
    </div>
  )
}

export { HeadersViewer }
