import { CircleAlert, History, Play } from "lucide-react"
import type { ComponentProps, KeyboardEvent, ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Kbd } from "../kbd"
import { Textarea } from "../textarea"
import { capText, previewCellText, resultSummary } from "./cells"

export interface SqlResult {
  rowCount: number
  durationMs: number
  truncated?: boolean
}

export interface SqlConsoleProps extends Omit<ComponentProps<"div">, "children" | "defaultValue" | "onChange"> {
  query?: string
  defaultQuery?: string
  onQueryChange?: (query: string) => void
  onRun: (query: string) => void
  running?: boolean
  result?: SqlResult
  summary?: ReactNode
  error?: ReactNode
  note?: ReactNode
  history?: readonly string[]
  onHistorySelect?: (query: string) => void
  maxHistory?: number
  maxQueryLength?: number
  label?: string
  runLabel?: string
  runningText?: string
  historyLabel?: string
  shortcutHint?: string
  children?: ReactNode
}

export interface SqlConsoleLabels {
  label: string
  runLabel: string
  runningText: string
  historyLabel: string
  shortcutHint: string
}

export const sqlConsoleLabels: SqlConsoleLabels = {
  label: "SQL query",
  runLabel: "Run",
  runningText: "Running…",
  historyLabel: "History",
  shortcutHint: "Ctrl Enter",
}

const noHistory: readonly string[] = []

function SqlConsole({
  query,
  defaultQuery = "",
  onQueryChange,
  onRun,
  running = false,
  result,
  summary,
  error,
  note,
  history = noHistory,
  onHistorySelect,
  maxHistory = 20,
  maxQueryLength = 20_000,
  label = sqlConsoleLabels.label,
  runLabel = sqlConsoleLabels.runLabel,
  runningText = sqlConsoleLabels.runningText,
  historyLabel = sqlConsoleLabels.historyLabel,
  shortcutHint = sqlConsoleLabels.shortcutHint,
  className,
  children,
  ...props
}: SqlConsoleProps) {
  const [current, setCurrent] = useControllable(query, defaultQuery, onQueryChange)
  const canRun = current.trim().length > 0 && !running
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const recent = [...new Set(history)].slice(0, Math.max(0, Math.floor(Number.isFinite(maxHistory) ? maxHistory : 20)))

  const run = () => {
    if (canRun) onRun(current)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault()
      run()
    }
  }

  const status = running ? runningText : hasError ? null : (summary ?? (result ? resultSummary(result) : null))

  return (
    <div data-slot="sql-console" className={cn("grid min-w-0 content-start gap-3", className)} {...props}>
      <div className="min-w-0 overflow-hidden rounded-xl border border-border bg-surface">
        <Textarea
          aria-label={label}
          value={current}
          maxLength={maxQueryLength}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          dir="ltr"
          onChange={(event) => setCurrent(event.target.value)}
          onKeyDown={onKeyDown}
          className="min-h-30 rounded-none bg-muted px-3 py-2.5 font-mono text-xs leading-[1.55] inset-ring-0 focus-visible:ring-0 focus-visible:inset-ring-2"
        />
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 p-2">
          <Button variant="primary" size="sm" loading={running} disabled={!canRun} onClick={run}>
            {!running && <Play aria-hidden />}
            {runLabel}
          </Button>
          {shortcutHint && <Kbd className="max-sm:hidden">{shortcutHint}</Kbd>}
          <span
            aria-live="polite"
            data-slot="sql-console-status"
            className="min-w-0 text-xs text-muted-foreground tabular-nums"
          >
            {status}
          </span>
          {note && <span className="min-w-0 flex-1 text-xs text-muted-foreground">{note}</span>}
        </div>
      </div>
      {hasError && (
        <div
          role="alert"
          data-slot="sql-console-error"
          className="flex min-w-0 items-start gap-2 rounded-lg bg-danger-soft p-2.5 text-sm text-danger"
        >
          <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
          <div className="min-w-0 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]" dir="auto">
            {error}
          </div>
        </div>
      )}
      {children}
      {recent.length > 0 && (
        <section data-slot="sql-console-history" aria-label={historyLabel} className="grid min-w-0 gap-1">
          <span className="flex min-w-0 items-center gap-1.5 text-2xs font-semibold text-muted-foreground">
            <History aria-hidden className="size-3.5" />
            {historyLabel}
          </span>
          <ul className="grid min-w-0 gap-px">
            {recent.map((item) => (
              <li key={item} className="min-w-0">
                <button
                  type="button"
                  data-slot="sql-console-history-item"
                  title={capText(item, 2000).text}
                  disabled={!onHistorySelect}
                  onClick={() => onHistorySelect?.(item)}
                  className="flex min-h-7 w-full min-w-0 items-center rounded-md px-2 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-45"
                >
                  <span className="min-w-0 truncate font-mono text-xs" dir="ltr">
                    {previewCellText(item, 200)}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

export { SqlConsole }
