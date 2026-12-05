import { useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { formatBytes } from "../data-display/files"
import { JsonViewer } from "../data-display/json-viewer"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { revealInvisibles, splitLines } from "../data-display/text"
import { Tag } from "../tag"
import {
  capText,
  cellLimits,
  hexDump,
  isBlob,
  jsonTokens,
  makeTimeFormatter,
  prettyJson,
  stripBidi,
  viewCell,
  type BlobValue,
  type CellValue,
  type DataColumn,
  type JsonTokenKind,
} from "./cells"

export interface ValueViewerLabels {
  empty: string
  emptyString: string
  noPreview: string
  invalidJson: string
  clippedText: (shown: string, total: string) => string
  clippedBytes: (shown: string, total: string) => string
  clippedLines: (shown: string, total: string) => string
  jsonView: string
  tree: string
  text: string
  jsonTree: string
  showMore: (count: number) => string
  omitted: (count: number) => string
}

export type JsonView = "tree" | "text"

export const valueViewerLabels: ValueViewerLabels = {
  empty: "Select a cell to see its value.",
  emptyString: "Empty string",
  noPreview: "No preview for this value.",
  invalidJson: "Not valid JSON, shown as text.",
  clippedText: (shown, total) => `Showing the first ${shown} of ${total} characters.`,
  clippedBytes: (shown, total) => `Showing the first ${shown} of ${total}.`,
  clippedLines: (shown, total) => `Showing the first ${shown} of ${total} lines.`,
  jsonView: "Show JSON as",
  tree: "Tree",
  text: "Text",
  jsonTree: "JSON value",
  showMore: (count) => `Show ${count} more`,
  omitted: (count) => (count === 1 ? "1 more item not shown" : `${count} more items not shown`),
}

const maxTreeInput = 200_000

const maxLines = 5000

export interface ValueViewerProps extends Omit<ComponentProps<"div">, "children"> {
  column?: DataColumn
  value?: CellValue
  timeZone?: string
  actions?: ReactNode
  blobPreview?: ReactNode
  maxChars?: number
  maxBytes?: number
  jsonView?: JsonView
  defaultJsonView?: JsonView
  onJsonViewChange?: (view: JsonView) => void
  jsonMaxDepth?: number
  jsonMaxNodes?: number
  jsonPageSize?: number
  labels?: Partial<ValueViewerLabels>
}

const tokenTones: Record<JsonTokenKind, string> = {
  key: "font-medium text-foreground",
  string: "text-ok",
  number: "text-agent",
  literal: "text-primary",
  plain: "",
}

const codeClass =
  "max-h-80 min-w-0 overflow-auto rounded-lg bg-muted px-3 py-2.5 font-mono text-xs leading-[1.55] whitespace-pre [scrollbar-width:thin]"

function JsonCode({ text }: { text: string }) {
  const tokens = useMemo(() => jsonTokens(text), [text])
  return (
    <pre data-slot="value-viewer-json" dir="ltr" className={codeClass}>
      {tokens.map((token) =>
        token.kind === "plain" ? (
          token.text
        ) : (
          <span key={token.start} data-token={token.kind} className={tokenTones[token.kind]}>
            {token.text}
          </span>
        ),
      )}
    </pre>
  )
}

const count = (value: number) => new Intl.NumberFormat("en-US").format(value)

function Note({ children }: { children: ReactNode }) {
  return <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{children}</p>
}

function Header({ type, meta, actions }: { type: string; meta?: ReactNode; actions?: ReactNode }) {
  return (
    <div data-slot="value-viewer-header" className="flex min-w-0 flex-wrap items-center gap-2">
      <Tag mono>{type}</Tag>
      {meta && <span className="min-w-0 truncate text-sm text-muted-foreground tabular-nums">{meta}</span>}
      {actions && <span className="ms-auto flex shrink-0 items-center gap-1">{actions}</span>}
    </div>
  )
}

function RevealedText({ text, maxChars, labels }: { text: string; maxChars: number; labels: ValueViewerLabels }) {
  const capped = capText(text, maxChars)
  const { lines, hidden } = splitLines(capped.text, { maxLines, maxLineLength: maxChars })
  return (
    <>
      <p
        data-slot="value-viewer-text"
        dir="auto"
        className="min-w-0 text-sm leading-normal whitespace-pre-wrap [overflow-wrap:anywhere]"
      >
        {lines.map((line, index) => {
          const number = index + 1
          return (
            <span key={number} className="block min-h-5">
              {revealInvisibles(line).map((segment) =>
                segment.hidden ? (
                  <span
                    key={segment.start}
                    className="mx-px rounded-xs bg-warn-soft px-0.5 font-mono text-2xs text-warn"
                    title={segment.hidden}
                  >
                    {segment.hidden}
                  </span>
                ) : (
                  <bdi key={segment.start}>{segment.text}</bdi>
                ),
              )}
            </span>
          )
        })}
      </p>
      {capped.hidden > 0 && <Note>{labels.clippedText(count(capped.text.length), count(text.length))}</Note>}
      {hidden > 0 && <Note>{labels.clippedLines(count(lines.length), count(lines.length + hidden))}</Note>}
    </>
  )
}

function BlobBody({
  blob,
  preview,
  maxBytes,
  labels,
}: {
  blob: BlobValue
  preview?: ReactNode
  maxBytes: number
  labels: ValueViewerLabels
}) {
  const dump = useMemo(() => (blob.bytes ? hexDump(blob.bytes, { maxBytes }) : null), [blob.bytes, maxBytes])
  const frame = preview ? (
    <div
      data-slot="value-viewer-blob-preview"
      className="grid min-w-0 place-items-center overflow-hidden rounded-lg bg-[image:repeating-conic-gradient(var(--color-muted)_0_25%,var(--color-surface)_0_50%)] bg-size-[14px_14px] p-3"
    >
      {preview}
    </div>
  ) : null
  if (!dump || dump.rows.length === 0)
    return (
      <>
        {frame}
        <Note>{labels.noPreview}</Note>
      </>
    )
  return (
    <>
      {frame}
      <pre
        data-slot="value-viewer-hex"
        dir="ltr"
        className="max-h-80 min-w-0 overflow-auto rounded-lg bg-muted px-3 py-2.5 font-mono text-2xs leading-normal tabular-nums"
      >
        {dump.rows.map((row) => (
          <span key={row.offset} className="block whitespace-pre">
            <span className="text-muted-foreground">{row.offset}</span>
            {"  "}
            {row.hex.padEnd(47, " ")}
            {"  "}
            <span className="text-muted-foreground">{row.ascii}</span>
          </span>
        ))}
      </pre>
      {dump.hidden > 0 && (
        <Note>{labels.clippedBytes(formatBytes(dump.shown), formatBytes(dump.shown + dump.hidden))}</Note>
      )}
    </>
  )
}

function parseJson(text: string): { ok: true; value: unknown } | { ok: false } {
  try {
    return { ok: true, value: JSON.parse(text) as unknown }
  } catch {
    return { ok: false }
  }
}

function ValueViewer({
  column,
  value = null,
  timeZone = "UTC",
  actions,
  blobPreview,
  maxChars = cellLimits.text,
  maxBytes = cellLimits.hexBytes,
  jsonView,
  defaultJsonView = "tree",
  onJsonViewChange,
  jsonMaxDepth = 8,
  jsonMaxNodes = 2000,
  jsonPageSize = 50,
  labels: labelOverrides,
  className,
  ...props
}: ValueViewerProps) {
  const labels = { ...valueViewerLabels, ...labelOverrides }
  const formatTime = useMemo(() => makeTimeFormatter(timeZone), [timeZone])
  const json = useMemo(
    () => (column?.type === "json" && typeof value === "string" ? prettyJson(value, { maxChars }) : null),
    [column?.type, value, maxChars],
  )
  const parsed = useMemo(
    () =>
      column?.type === "json" && typeof value === "string" && value.length <= maxTreeInput
        ? parseJson(stripBidi(value))
        : null,
    [column?.type, value],
  )
  const [shownJson, setShownJson] = useControllable(jsonView, defaultJsonView, onJsonViewChange)
  const root = cn("grid min-w-0 content-start gap-2", className)

  if (!column) {
    return (
      <div data-slot="value-viewer" data-kind="none" className={root} {...props}>
        <Note>{labels.empty}</Note>
      </div>
    )
  }

  const view = viewCell(value, column, formatTime)
  const typeName = (column.declaredType ?? column.type).toUpperCase()
  let body: ReactNode
  let header: ReactNode

  switch (view.kind) {
    case "null":
      header = <Header type={typeName} actions={actions} />
      body = <span className="py-2 font-mono text-2xs text-muted-foreground italic">NULL</span>
      break
    case "blob":
      header = <Header type="BLOB" meta={[view.size, view.mime].filter(Boolean).join(" · ")} actions={actions} />
      body = isBlob(value) ? <BlobBody blob={value} preview={blobPreview} maxBytes={maxBytes} labels={labels} /> : null
      break
    case "json":
      header = (
        <Header
          type="JSON"
          meta={typeof value === "string" ? `${count(value.length)} chars` : undefined}
          actions={actions}
        />
      )
      body = json && (
        <>
          {parsed?.ok && (
            <SegmentedControl
              data-slot="value-viewer-json-view"
              aria-label={labels.jsonView}
              value={shownJson}
              onValueChange={(next) => setShownJson(next === "text" ? "text" : "tree")}
              className="justify-self-start"
            >
              <SegmentedControlItem value="tree">{labels.tree}</SegmentedControlItem>
              <SegmentedControlItem value="text">{labels.text}</SegmentedControlItem>
            </SegmentedControl>
          )}
          {parsed?.ok && shownJson === "tree" ? (
            <JsonViewer
              label={labels.jsonTree}
              value={parsed.value}
              maxDepth={jsonMaxDepth}
              maxNodes={jsonMaxNodes}
              pageSize={jsonPageSize}
              showMoreLabel={labels.showMore}
              omittedLabel={labels.omitted}
              className="max-h-80 rounded-lg bg-muted px-2 py-2"
            />
          ) : (
            <JsonCode text={stripBidi(json.text)} />
          )}
          {!json.valid && <Note>{labels.invalidJson}</Note>}
          {json.truncated && typeof value === "string" && !(parsed?.ok && shownJson === "tree") && (
            <Note>{labels.clippedText(count(json.text.length), count(value.length))}</Note>
          )}
        </>
      )
      break
    case "time":
      header = <Header type={column.timeUnit === "ms" ? "UNIX TIME MS" : "UNIX TIME"} actions={actions} />
      body = (
        <div data-slot="value-viewer-time" className="grid min-w-0 gap-1">
          <span className="truncate font-mono text-sm tabular-nums">{view.raw}</span>
          <span className="truncate text-sm text-muted-foreground tabular-nums" title={view.iso}>
            {view.text} {timeZone}
          </span>
        </div>
      )
      break
    case "number":
    case "bool":
      header = <Header type={typeName} actions={actions} />
      body = (
        <span className="min-w-0 font-mono text-sm tabular-nums [overflow-wrap:anywhere]">
          {typeof value === "string" ? capText(value, maxChars).text : view.text}
        </span>
      )
      break
    case "text":
      header = <Header type={typeName} actions={actions} />
      body =
        typeof value === "string" && value.length > 0 ? (
          <RevealedText text={value} maxChars={maxChars} labels={labels} />
        ) : (
          <span className="font-mono text-2xs text-muted-foreground italic">{labels.emptyString}</span>
        )
      break
  }

  return (
    <div data-slot="value-viewer" data-kind={view.kind} className={root} {...props}>
      {header}
      {body}
    </div>
  )
}

export { ValueViewer }
