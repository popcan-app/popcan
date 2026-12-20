import { useMemo, useState, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { diffStats, splitRows, wordMarks, type DiffLine, type SplitSide, type WordRange } from "./diff"
import { revealInvisibles } from "./text"

export type DiffViewMode = "unified" | "split"

export interface DiffViewLabels {
  empty: string
  addedLabel: string
  removedLabel: string
  moreLines: (count: number) => string
  modeLabel: string
  unifiedLabel: string
  splitLabel: string
}

export const diffViewLabels: DiffViewLabels = {
  empty: "No changes",
  addedLabel: "Added",
  removedLabel: "Removed",
  moreLines: (count) => (count === 1 ? "1 more line" : `${count} more lines`),
  modeLabel: "Layout",
  unifiedLabel: "Unified",
  splitLabel: "Side by side",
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
  mode?: DiffViewMode
  defaultMode?: DiffViewMode
  onModeChange?: (mode: DiffViewMode) => void
  words?: boolean
  empty?: ReactNode
  addedLabel?: string
  removedLabel?: string
  moreLines?: (count: number) => string
  modeLabel?: string
  unifiedLabel?: string
  splitLabel?: string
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

const markTone = {
  add: "bg-ok/25",
  remove: "bg-danger/25",
  context: "",
} as const

interface Piece {
  start: number
  text: string
  marked: boolean
}

function pieces(text: string, marks: readonly WordRange[] | undefined): Piece[] {
  if (!marks || marks.length === 0) return [{ start: 0, text, marked: false }]
  const out: Piece[] = []
  let at = 0
  for (const mark of marks) {
    const start = Math.min(Math.max(mark.start, at), text.length)
    const end = Math.min(Math.max(mark.end, start), text.length)
    if (start > at) out.push({ start: at, text: text.slice(at, start), marked: false })
    if (end > start) out.push({ start, text: text.slice(start, end), marked: true })
    at = end
  }
  if (at < text.length) out.push({ start: at, text: text.slice(at), marked: false })
  return out
}

function Visible({ text, offset }: { text: string; offset: number }): ReactNode {
  return revealInvisibles(text).map((segment) =>
    segment.hidden ? (
      <span
        key={offset + segment.start}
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
}

function LineText({ line, width, marks }: { line: DiffLine; width: number; marks?: readonly WordRange[] }) {
  const clipped = line.text.length > width
  const shown = clipped ? line.text.slice(0, width) : line.text
  return (
    <>
      {pieces(shown, marks).map((piece) =>
        piece.marked ? (
          <mark key={piece.start} data-slot="diff-word" className={cn("rounded-xs text-inherit", markTone[line.kind])}>
            <Visible text={piece.text} offset={piece.start} />
          </mark>
        ) : (
          <Visible key={piece.start} text={piece.text} offset={piece.start} />
        ),
      )}
      {clipped && (
        <span data-slot="diff-clipped" className="text-muted-foreground">
          …
        </span>
      )}
    </>
  )
}

interface CellProps {
  line: DiffLine
  width: number
  wrap: boolean
  marks?: readonly WordRange[]
  addedLabel: string
  removedLabel: string
}

function Cell({ line, width, wrap, marks, addedLabel, removedLabel }: CellProps) {
  const Text = line.kind === "add" ? "ins" : line.kind === "remove" ? "del" : "span"
  return (
    <Text
      className={cn(
        "min-w-0 flex-1 pe-3 no-underline",
        wrap ? "whitespace-pre-wrap [overflow-wrap:anywhere]" : "whitespace-pre",
      )}
    >
      {line.kind !== "context" && <span className="sr-only">{line.kind === "add" ? addedLabel : removedLabel}: </span>}
      <LineText line={line} width={width} marks={marks} />
    </Text>
  )
}

function LineNumber({ value }: { value?: number }) {
  return (
    <span aria-hidden className="w-10 shrink-0 pe-2 text-end text-muted-foreground tabular-nums select-none">
      {value ?? ""}
    </span>
  )
}

function Sign({ line, inset }: { line: DiffLine; inset: boolean }) {
  return (
    <span aria-hidden className={cn("w-5 shrink-0 text-center select-none", inset && "ms-1", signTone[line.kind])}>
      {signs[line.kind]}
    </span>
  )
}

const kinds = new Set<string>(["add", "remove", "context"])

function sameLines(a: readonly DiffLine[], b: readonly DiffLine[]): boolean {
  if (a.length !== b.length) return false
  for (let index = 0; index < a.length; index += 1) {
    const x = a[index]
    const y = b[index]
    if (x === y) continue
    if (x?.kind !== y?.kind || x?.text !== y?.text || x?.oldNumber !== y?.oldNumber || x?.newNumber !== y?.newNumber)
      return false
  }
  return true
}

function useShownLines(lines: readonly DiffLine[], cap: number): { shown: DiffLine[]; hidden: number } {
  const known = lines.filter((line) => kinds.has(line.kind))
  const next = known.slice(0, cap)
  const [kept, setKept] = useState(next)
  const same = sameLines(kept, next)
  if (!same) setKept(next)
  return { shown: same ? kept : next, hidden: known.length - next.length }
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
  mode: modeProp,
  defaultMode = "unified",
  onModeChange,
  words = true,
  empty = diffViewLabels.empty,
  addedLabel = diffViewLabels.addedLabel,
  removedLabel = diffViewLabels.removedLabel,
  moreLines = diffViewLabels.moreLines,
  modeLabel = diffViewLabels.modeLabel,
  unifiedLabel = diffViewLabels.unifiedLabel,
  splitLabel = diffViewLabels.splitLabel,
  className,
  ...props
}: DiffViewProps) {
  const cap = Math.max(0, Math.floor(Number.isFinite(maxLines) ? maxLines : 0))
  const [mode, setMode] = useControllable(modeProp, defaultMode, onModeChange)
  const { shown, hidden } = useShownLines(lines, cap)
  const width = Math.max(1, Math.floor(Number.isFinite(maxLineLength) ? maxLineLength : 1))
  const stats = diffStats(lines)
  const marks = useMemo(() => (words ? wordMarks(shown) : new Map<number, WordRange[]>()), [shown, words])
  const rows = useMemo(() => (mode === "split" ? splitRows(shown) : []), [shown, mode])
  const cell = { width, wrap, addedLabel, removedLabel }

  const side = (entry: SplitSide | undefined, kind: "old" | "new") =>
    entry ? (
      <div
        data-slot="diff-side"
        data-kind={entry.line.kind}
        aria-hidden={kind === "new" && entry.line.kind === "context" ? true : undefined}
        className={cn("flex min-h-5 min-w-0", kind === "old" && "border-e border-border", rowTone[entry.line.kind])}
      >
        {lineNumbers && <LineNumber value={kind === "old" ? entry.line.oldNumber : entry.line.newNumber} />}
        <Sign line={entry.line} inset={!lineNumbers} />
        <Cell line={entry.line} marks={marks.get(entry.index)} {...cell} />
      </div>
    ) : (
      <div
        data-slot="diff-side"
        data-kind="none"
        className={cn("min-h-5 min-w-0 bg-muted", kind === "old" && "border-e border-border")}
      />
    )

  return (
    <div
      data-slot="diff-view"
      data-mode={mode}
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-lg bg-surface inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <div data-slot="diff-view-header" className="flex min-h-8 min-w-0 flex-wrap items-center gap-2 px-3 py-1 text-xs">
        {title && <div className="min-w-0 flex-1 truncate font-medium">{title}</div>}
        {onModeChange && (
          <SegmentedControl
            aria-label={modeLabel}
            value={mode}
            onValueChange={(value) => setMode(value === "split" ? "split" : "unified")}
          >
            <SegmentedControlItem value="unified">{unifiedLabel}</SegmentedControlItem>
            <SegmentedControlItem value="split">{splitLabel}</SegmentedControlItem>
          </SegmentedControl>
        )}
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
      {shown.length === 0 && hidden === 0 ? (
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
          {mode === "split" ? (
            <div dir="ltr" className={cn("grid min-w-0 grid-cols-2 font-mono text-xs/5", !wrap && "w-max min-w-full")}>
              {rows.map((row) => (
                <div
                  key={`${row.left?.index ?? ""}-${row.right?.index ?? ""}`}
                  data-slot="diff-row"
                  className="col-span-2 grid min-w-0 grid-cols-subgrid"
                >
                  {side(row.left, "old")}
                  {side(row.right, "new")}
                </div>
              ))}
            </div>
          ) : (
            <div dir="ltr" className={cn("grid min-w-0 font-mono text-xs/5", !wrap && "w-max min-w-full")}>
              {shown
                .map((line, position) => ({ line, position }))
                .map(({ line, position }) => (
                  <div
                    key={position}
                    data-slot="diff-line"
                    data-kind={line.kind}
                    className={cn("flex min-h-5 min-w-0", rowTone[line.kind])}
                  >
                    {lineNumbers && (
                      <>
                        <LineNumber value={line.oldNumber} />
                        <LineNumber value={line.newNumber} />
                      </>
                    )}
                    <Sign line={line} inset={!lineNumbers} />
                    <Cell line={line} marks={marks.get(position)} {...cell} />
                  </div>
                ))}
            </div>
          )}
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
