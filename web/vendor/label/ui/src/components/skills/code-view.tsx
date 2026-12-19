import { useId, type ComponentProps, type SyntheticEvent } from "react"
import { cn } from "../../lib/utils"
import { splitLines } from "../data-display/text"
import { clampLine, countLines, lineAtOffset, lineMarks, type CodeProblem, type LineMark } from "./code-model"

const markTones = {
  error: "bg-danger",
  warning: "bg-warn",
  info: "bg-primary",
} as const

const markShapes = {
  error: "rounded-full",
  warning: "rotate-45 rounded-xs",
  info: "rounded-xs",
} as const

export interface CodeViewProps extends Omit<ComponentProps<"div">, "children" | "onChange"> {
  label: string
  value: string
  onValueChange?: (value: string) => void
  readOnly?: boolean
  currentLine?: number
  onCurrentLineChange?: (line: number) => void
  problems?: readonly CodeProblem[]
  maxLines?: number
  maxLength?: number
  maxMarks?: number
  moreLines?: (count: number) => string
  markText?: (mark: LineMark) => string
  markLabel?: (line: number, severity: string, messages: string) => string
}

export interface CodeViewLabels {
  moreLines: (count: number) => string
  markLabel: (line: number, severity: string, messages: string) => string
}

export const codeViewLabels: CodeViewLabels = {
  moreLines: (count) => (count === 1 ? "1 more line not shown" : `${count} more lines not shown`),
  markLabel: (line, severity, messages) => `Line ${line}, ${severity}: ${messages}`,
}

function markTextOf(mark: LineMark, markLabel: CodeViewLabels["markLabel"]) {
  const extra = mark.count > mark.messages.length ? ` (+${mark.count - mark.messages.length})` : ""
  return markLabel(mark.line, mark.severity, `${mark.messages.join("; ")}${extra}`)
}

const noProblems: readonly CodeProblem[] = []

const lineTop = (line: number) => `calc(${line - 1} * 1.25rem + 0.625rem)`

function CodeView({
  label,
  value,
  onValueChange,
  readOnly,
  currentLine,
  onCurrentLineChange,
  problems = noProblems,
  maxLines = 5000,
  maxLength = 500_000,
  maxMarks = 200,
  moreLines = codeViewLabels.moreLines,
  markText,
  markLabel = codeViewLabels.markLabel,
  className,
  ...props
}: CodeViewProps) {
  const summaryId = useId()
  const editable = readOnly === undefined ? onValueChange !== undefined : !readOnly
  const shown = editable ? null : splitLines(value, { maxLines })
  const lineCount = shown ? shown.lines.length : countLines(value)
  const marks = lineMarks(problems, lineCount).slice(0, Math.max(0, maxMarks))
  const current = clampLine(currentLine, lineCount)
  const digits = String(lineCount).length
  const numbers = Array.from({ length: lineCount }, (_, index) => index + 1).join("\n")

  const reportLine = (event: SyntheticEvent<HTMLTextAreaElement>) => {
    if (!onCurrentLineChange) return
    const line = lineAtOffset(event.currentTarget.value, event.currentTarget.selectionStart)
    if (line !== current) onCurrentLineChange(line)
  }

  return (
    <div
      data-slot="code-view"
      data-editable={editable || undefined}
      className={cn("flex min-h-0 min-w-0 flex-col bg-surface", className)}
      {...props}
    >
      <div
        data-slot="code-view-scroll"
        role={editable ? undefined : "region"}
        aria-label={editable ? undefined : label}
        aria-describedby={!editable && marks.length > 0 ? summaryId : undefined}
        tabIndex={editable ? undefined : 0}
        className="min-h-0 min-w-0 flex-1 overflow-auto font-mono text-xs leading-5 outline-hidden [scrollbar-width:thin] focus-visible:inset-ring-2 focus-visible:inset-ring-ring"
      >
        <div dir="ltr" className="relative grid min-h-full w-max min-w-full grid-cols-[auto_minmax(0,1fr)]">
          <div
            data-slot="code-view-gutter"
            aria-hidden
            className="sticky start-0 z-10 bg-surface ps-3.5 pe-2.5 text-end text-muted-foreground tabular-nums select-none"
            style={{ minWidth: `calc(${digits}ch + 1.5rem)` }}
          >
            <pre className="m-0 py-2.5 font-mono">{numbers}</pre>
            {current !== null && (
              <span
                className="absolute end-2.5 bg-surface ps-1 font-medium text-foreground"
                style={{ top: lineTop(current) }}
              >
                {current}
              </span>
            )}
            {marks.map((mark) => (
              <span
                key={mark.line}
                data-slot="code-view-mark"
                data-severity={mark.severity}
                title={markText ? markText(mark) : markTextOf(mark, markLabel)}
                className="absolute start-1 grid h-5 w-2.5 place-items-center"
                style={{ top: lineTop(mark.line) }}
              >
                <span className={cn("size-2", markTones[mark.severity], markShapes[mark.severity])} />
              </span>
            ))}
          </div>
          <div className="relative min-w-0">
            {current !== null && (
              <div
                data-slot="code-view-current-line"
                aria-hidden
                className="pointer-events-none absolute inset-x-0 h-5 bg-selected"
                style={{ top: lineTop(current) }}
              />
            )}
            {editable ? (
              <textarea
                data-slot="code-view-input"
                aria-label={label}
                aria-describedby={marks.length > 0 ? summaryId : undefined}
                value={value}
                maxLength={maxLength}
                rows={lineCount}
                wrap="off"
                spellCheck={false}
                autoCapitalize="off"
                autoComplete="off"
                autoCorrect="off"
                dir="ltr"
                className="relative block min-h-full w-full min-w-full resize-none overflow-hidden bg-transparent py-2.5 ps-3.5 pe-3.5 font-mono text-xs leading-5 whitespace-pre outline-hidden field-sizing-content focus-visible:inset-ring-2 focus-visible:inset-ring-ring"
                onChange={(event) => onValueChange?.(event.currentTarget.value)}
                onSelect={reportLine}
              />
            ) : (
              <pre
                data-slot="code-view-text"
                dir="ltr"
                className="relative m-0 py-2.5 ps-3.5 pe-3.5 font-mono whitespace-pre"
              >
                {shown?.lines.join("\n")}
              </pre>
            )}
          </div>
        </div>
      </div>
      {shown && shown.hidden > 0 && (
        <p
          data-slot="code-view-more"
          className="border-t border-border px-3 py-1 text-2xs text-muted-foreground tabular-nums"
        >
          {moreLines(shown.hidden)}
        </p>
      )}
      {marks.length > 0 && (
        <ul id={summaryId} className="sr-only">
          {marks.map((mark) => (
            <li key={mark.line}>{markText ? markText(mark) : markTextOf(mark, markLabel)}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

export { CodeView }
