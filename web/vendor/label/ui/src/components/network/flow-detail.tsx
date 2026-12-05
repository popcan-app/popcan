import { FileQuestion } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { formatBytes } from "../data-display/files"
import type { HeaderEntry } from "../data-display/headers"
import { HeadersViewer } from "../data-display/headers-viewer"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../tabs"
import {
  formatFlowDuration,
  previewFlowBody,
  sanitizeFlowText,
  httpStatusClassOf,
  httpStatusTextClass,
  isBinaryContentType,
} from "./traffic"

export interface FlowMessage {
  headers: readonly HeaderEntry[]
  body?: string | null
  bodySize?: number | null
  binary?: boolean
  contentType?: string
}

export type FlowTab = "request" | "response"

export interface FlowDetailLabels {
  request: string
  response: string
  headers: string
  body: string
  noBody: string
  noResponse: string
  pending: string
  failed: string
  binary: (size: string) => string
  truncated: (shown: number, total: number) => string
}

export const defaultFlowDetailLabels: FlowDetailLabels = {
  request: "Request",
  response: "Response",
  headers: "Headers",
  body: "Body",
  noBody: "No body",
  noResponse: "No response yet",
  pending: "Waiting",
  failed: "Failed",
  binary: (size) => `Binary body · ${size}`,
  truncated: (shown, total) => `Showing the first ${shown} of ${total} characters`,
}

export interface FlowDetailProps extends Omit<ComponentProps<"section">, "children"> {
  method: string
  host: string
  path: string
  status: number | null
  failed?: boolean
  durationMs?: number | null
  request: FlowMessage
  response?: FlowMessage | null
  tab?: FlowTab
  defaultTab?: FlowTab
  onTabChange?: (tab: FlowTab) => void
  maxPreviewChars?: number
  revealSensitive?: boolean
  labels?: Partial<FlowDetailLabels>
}

interface BodyProps {
  message: FlowMessage
  maxChars: number
  labels: FlowDetailLabels
}

function FlowBody({ message, maxChars, labels }: BodyProps) {
  const preview = previewFlowBody(message.body, maxChars, message.binary ?? isBinaryContentType(message.contentType))
  const size = message.bodySize ?? preview.total
  if (preview.kind === "binary") {
    return (
      <p
        data-slot="flow-detail-binary"
        className="flex min-w-0 items-center gap-2 rounded-md bg-muted px-3 py-2 text-xs text-muted-foreground [&_svg]:size-4 [&_svg]:shrink-0"
      >
        <FileQuestion aria-hidden />
        <span className="min-w-0 tabular-nums [overflow-wrap:anywhere]">{labels.binary(formatBytes(size))}</span>
      </p>
    )
  }
  if (preview.kind === "empty") {
    return (
      <p data-slot="flow-detail-no-body" className="text-xs text-muted-foreground">
        {labels.noBody}
      </p>
    )
  }
  return (
    <div className="grid min-w-0 gap-1">
      <pre
        data-slot="flow-detail-body"
        dir="auto"
        tabIndex={0}
        className="max-h-80 min-w-0 overflow-auto rounded-md bg-muted px-3 py-2 font-mono text-xs/5 whitespace-pre-wrap outline-none select-text [overflow-wrap:anywhere] focus-visible:ring-2 focus-visible:ring-ring"
      >
        {preview.text}
      </pre>
      {preview.truncated && (
        <p data-slot="flow-detail-truncated" className="text-xs text-muted-foreground tabular-nums">
          {labels.truncated(preview.shown, preview.total)}
        </p>
      )}
    </div>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 gap-1.5">
      <h4 className="text-2xs font-semibold text-muted-foreground">{title}</h4>
      {children}
    </div>
  )
}

function isTab(value: string): value is FlowTab {
  return value === "request" || value === "response"
}

function FlowDetail({
  method,
  host,
  path,
  status,
  failed = false,
  durationMs = null,
  request,
  response = null,
  tab,
  defaultTab = "response",
  onTabChange,
  maxPreviewChars = 65_536,
  revealSensitive = false,
  labels: labelOverrides,
  className,
  ...props
}: FlowDetailProps) {
  const labels = { ...defaultFlowDetailLabels, ...labelOverrides }
  const kind = httpStatusClassOf(status, failed)
  const statusLabel = kind === "pending" ? labels.pending : failed || status === null ? labels.failed : String(status)
  const url = sanitizeFlowText(host) + sanitizeFlowText(path)
  const safeMethod = sanitizeFlowText(method)

  const message = (value: FlowMessage | null) =>
    value === null ? (
      <p data-slot="flow-detail-no-response" className="text-sm text-muted-foreground">
        {labels.noResponse}
      </p>
    ) : (
      <div className="grid min-w-0 gap-3">
        <Section title={labels.headers}>
          <HeadersViewer headers={value.headers} revealSensitive={revealSensitive} />
        </Section>
        <Section title={labels.body}>
          <FlowBody message={value} maxChars={maxPreviewChars} labels={labels} />
        </Section>
      </div>
    )

  return (
    <section data-slot="flow-detail" className={cn("grid min-w-0 gap-3", className)} {...props}>
      <header className="grid min-w-0 gap-1">
        <p className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-xs">
          <span className="min-w-0 truncate font-mono font-semibold" title={safeMethod}>
            {safeMethod}
          </span>
          <span data-slot="flow-detail-status" className={cn("font-medium tabular-nums", httpStatusTextClass[kind])}>
            {statusLabel}
          </span>
          {durationMs !== null && (
            <span className="text-muted-foreground tabular-nums">{formatFlowDuration(durationMs)}</span>
          )}
        </p>
        <h3 data-slot="flow-detail-url" dir="auto" className="min-w-0 font-mono text-sm [overflow-wrap:anywhere]">
          {url}
        </h3>
      </header>
      <Tabs
        value={tab}
        defaultValue={defaultTab}
        onValueChange={(next) => {
          if (isTab(next)) onTabChange?.(next)
        }}
      >
        <TabsList>
          <TabsTrigger value="request">{labels.request}</TabsTrigger>
          <TabsTrigger value="response">{labels.response}</TabsTrigger>
        </TabsList>
        <TabsContent value="request">{message(request)}</TabsContent>
        <TabsContent value="response">{message(response)}</TabsContent>
      </Tabs>
    </section>
  )
}

export { FlowDetail }
