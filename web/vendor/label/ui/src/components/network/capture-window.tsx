import { Circle, Square, Trash2 } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { formatCount } from "../data-display/table"
import { Meter } from "../meter"
import { StatusDot } from "../status-dot"
import { formatCaptureElapsed } from "./traffic"

export interface CaptureWindowLabels {
  title: string
  capturing: string
  idle: string
  start: string
  stop: string
  clear: string
  elapsed: string
  count: (count: string) => string
  limit: (elapsed: string, max: string) => string
}

export const defaultCaptureWindowLabels: CaptureWindowLabels = {
  title: "Capture",
  capturing: "Capturing",
  idle: "Not capturing",
  start: "Start capture",
  stop: "Stop capture",
  clear: "Clear",
  elapsed: "Elapsed",
  count: (count) => `${count} requests`,
  limit: (elapsed, max) => `${elapsed} of ${max}`,
}

export interface CaptureWindowProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  capturing: boolean
  elapsedMs: number
  maxMs?: number
  count?: number
  onStart: () => void
  onStop: () => void
  onClear?: () => void
  pending?: boolean
  disabled?: boolean
  disabledReason?: ReactNode
  error?: ReactNode
  description?: ReactNode
  locale?: string
  labels?: Partial<CaptureWindowLabels>
}

function CaptureWindow({
  capturing,
  elapsedMs,
  maxMs,
  count,
  onStart,
  onStop,
  onClear,
  pending = false,
  disabled = false,
  disabledReason,
  error,
  description,
  locale = "en-US",
  labels: labelOverrides,
  className,
  ...props
}: CaptureWindowProps) {
  const labels = { ...defaultCaptureWindowLabels, ...labelOverrides }
  const titleId = useId()
  const reasonId = useId()
  const elapsed = formatCaptureElapsed(elapsedMs)
  const hasLimit = maxMs !== undefined && Number.isFinite(maxMs) && maxMs > 0
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const showReason = disabled && Boolean(disabledReason)

  return (
    <section
      data-slot="capture-window"
      data-state={capturing ? "capturing" : "idle"}
      aria-labelledby={titleId}
      className={cn("grid min-w-0 gap-3 rounded-lg border border-border bg-surface p-3.5", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h3 id={titleId} className="min-w-0 truncate text-sm font-semibold" title={labels.title}>
            {labels.title}
          </h3>
          <p
            data-slot="capture-window-status"
            role="status"
            className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
          >
            <StatusDot
              status={capturing ? "error" : "off"}
              label={null}
              className={capturing ? "motion-safe:animate-pulse" : undefined}
            />
            <span className="min-w-0 truncate">{capturing ? labels.capturing : labels.idle}</span>
          </p>
        </div>
        <p className="grid shrink-0 justify-items-end">
          <span className="sr-only">{labels.elapsed}</span>
          <span
            data-slot="capture-window-elapsed"
            className={cn("font-mono text-base font-semibold tabular-nums", !capturing && "text-muted-foreground")}
          >
            {elapsed}
          </span>
          {count !== undefined && Number.isFinite(count) && (
            <span data-slot="capture-window-count" className="text-xs text-muted-foreground tabular-nums">
              {labels.count(formatCount(count, locale))}
            </span>
          )}
        </p>
      </div>
      {hasLimit && (
        <Meter
          value={Math.max(0, elapsedMs)}
          max={maxMs}
          label={labels.elapsed}
          valueText={labels.limit(elapsed, formatCaptureElapsed(maxMs))}
          tone={capturing ? "danger" : "primary"}
        />
      )}
      {description && <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{description}</p>}
      {hasError && (
        <p
          data-slot="capture-window-error"
          role="alert"
          className="min-w-0 rounded-md bg-danger-soft px-2.5 py-1.5 text-xs text-danger [overflow-wrap:anywhere]"
        >
          {error}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {capturing ? (
          <Button variant="danger" loading={pending} disabled={disabled} onClick={onStop}>
            {!pending && <Square aria-hidden />}
            {labels.stop}
          </Button>
        ) : (
          <Button
            variant="primary"
            loading={pending}
            disabled={disabled}
            aria-describedby={showReason ? reasonId : undefined}
            onClick={onStart}
          >
            {!pending && <Circle aria-hidden />}
            {labels.start}
          </Button>
        )}
        {onClear && (
          <Button variant="quiet" disabled={capturing || !count} onClick={onClear}>
            <Trash2 aria-hidden />
            {labels.clear}
          </Button>
        )}
      </div>
      {showReason && (
        <p id={reasonId} data-slot="capture-window-reason" className="min-w-0 text-xs text-muted-foreground">
          {disabledReason}
        </p>
      )}
    </section>
  )
}

export { CaptureWindow }
