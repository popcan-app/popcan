import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { diffStats, type DiffLine } from "./diff"
import { revealInvisibles } from "./text"

export interface DiffViewLabels {
  empty: string
  addedLabel: string
  removedLabel: string
  moreLines: (count: number) => string
}

export const diffViewLabels: DiffViewLabels = {
  empty: "No changes",
  addedLabel: "Added",
  removedLabel: "Removed",
  moreLines: (count) => (count === 1 ? "1 more line" : `${count} more lines`),
}

export interface DiffViewProps extends Omit<ComponentProps<"div">, "children" | "title"> {
  lines: readonly DiffLine[]
  label: string
  title?: ReactNode
  lineNumbers?: boolean
  wrap?: boolean
  maxLines?: number
  maxLineLength?: number
  maxHeight?: keyof typeof heights
  empty?: ReactNode
  addedLabel?: string
  removedLabel?: string
  moreLines?: (count: number) => string
}

const heights = { sm: "max-h-40", md: "max-h-80", lg: "max-h-[32rem]", none: "" } as const

const signs = { add: "+", remove: "−", context: " " } as const

const rowTone = {
  add: "bg-ok-soft",
  remove: "bg-danger-soft",
  context: "",
} as const

const signTone = {
  add: "text-ok",
  remove: "text-danger",
  context: "text-muted-foreground",
} as const

function LineText({ text, width }: { text: string; width: number }) {
  const clipped = text.length > width
  const segments = revealInvisibles(clipped ? text.slice(0, width) : text).map((segment) =>
    segment.hidden ? (
      <span
        key={segment.start}
        data-slot="diff-invisible"
        title={segment.hidden}
        className="mx-px rounded-xs bg-warn-soft px-0.5 text-2xs text-warn"
      >
        {segment.hidden}
      </span>
    ) : (
      segment.text
    ),
  )
  return clipped
    ? [
        ...segments,
        <span key="clip" data-slot="diff-clipped" className="text-muted-foreground">
          …
        </span>,
      ]
    : segments
}

function DiffView({
  lines,
  label,
  title,
  lineNumbers = true,
  wrap = true,
  maxLines = 2000,
  maxLineLength = 4000,
  maxHeight = "none",
  empty = diffViewLabels.empty,
  addedLabel = diffViewLabels.addedLabel,
  removedLabel = diffViewLabels.removedLabel,
  moreLines = diffViewLabels.moreLines,
  className,
  ...props
}: DiffViewProps) {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxLines) ? maxLines : 0))
  const shown = lines.slice(0, cap)
  const rows = shown.map((line, position) => ({ line, position }))
  const hidden = lines.length - shown.length
  const width = Math.max(1, Math.floor(Number.isFinite(maxLineLength) ? maxLineLength : 1))
  const stats = diffStats(lines)
  return (
    <div
      data-slot="diff-view"
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-lg bg-surface inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <div data-slot="diff-view-header" className="flex min-h-8 min-w-0 flex-wrap items-center gap-2 px-3 py-1 text-xs">
        {title && <div className="min-w-0 flex-1 truncate font-medium">{title}</div>}
        <span className="ms-auto flex shrink-0 items-center gap-2 font-mono tabular-nums">
          <span className="text-ok">
            +{stats.added}
            <span className="sr-only"> {addedLabel}</span>
          </span>
          <span className="text-danger">
            −{stats.removed}
            <span className="sr-only"> {removedLabel}</span>
          </span>
        </span>
      </div>
      {lines.length === 0 ? (
        <p
          data-slot="diff-view-empty"
          className="border-t border-border px-3 py-4 text-center text-sm text-muted-foreground"
        >
          {empty}
        </p>
      ) : (
        <div
          data-slot="diff-view-body"
          role="region"
          aria-label={label}
          tabIndex={0}
          className={cn(
            "min-w-0 overflow-auto border-t border-border py-1 outline-hidden [scrollbar-width:thin] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
            heights[maxHeight],
          )}
        >
          <div dir="ltr" className={cn("grid min-w-0 font-mono text-xs/5", !wrap && "w-max min-w-full")}>
            {rows.map(({ line, position }) => {
              const Text = line.kind === "add" ? "ins" : line.kind === "remove" ? "del" : "span"
              return (
                <div
                  key={position}
                  data-slot="diff-line"
                  data-kind={line.kind}
                  className={cn("flex min-h-5 min-w-0", rowTone[line.kind])}
                >
                  {lineNumbers && (
                    <>
                      <span
                        aria-hidden
                        className="w-10 shrink-0 pe-2 text-end text-muted-foreground tabular-nums select-none"
                      >
                        {line.oldNumber ?? ""}
                      </span>
                      <span
                        aria-hidden
                        className="w-10 shrink-0 pe-2 text-end text-muted-foreground tabular-nums select-none"
                      >
                        {line.newNumber ?? ""}
                      </span>
                    </>
                  )}
                  <span
                    aria-hidden
                    className={cn("w-5 shrink-0 text-center select-none", !lineNumbers && "ms-1", signTone[line.kind])}
                  >
                    {signs[line.kind]}
                  </span>
                  <Text
                    className={cn(
                      "min-w-0 flex-1 pe-3 no-underline",
                      wrap ? "whitespace-pre-wrap [overflow-wrap:anywhere]" : "whitespace-pre",
                    )}
                  >
                    {line.kind !== "context" && (
                      <span className="sr-only">{line.kind === "add" ? addedLabel : removedLabel}: </span>
                    )}
                    <LineText text={line.text} width={width} />
                  </Text>
                </div>
              )
            })}
          </div>
          {hidden > 0 && (
            <p data-slot="diff-view-more" className="px-3 pt-1 font-sans text-xs text-muted-foreground tabular-nums">
              {moreLines(hidden)}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

export { DiffView }
