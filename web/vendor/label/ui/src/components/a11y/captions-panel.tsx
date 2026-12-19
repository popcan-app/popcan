import { useLayoutEffect, useMemo, useRef, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Panel } from "../panel"
import { Pill } from "../tag"

export interface CaptionLine {
  id: string
  text: string
  source?: string
  time?: string
}

export interface CaptionsPanelLabels {
  title: string
  history: string
  live: string
  paused: string
  empty: string
  partial: string
}

export const captionsPanelLabels: CaptionsPanelLabels = {
  title: "Captions",
  history: "Caption history",
  live: "Live",
  paused: "Paused",
  empty: "Captions appear here when someone speaks on the phone.",
  partial: "Still hearing",
}

export type CaptionsStatus = "live" | "paused" | "off"

export interface CaptionsPanelProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  lines: readonly CaptionLine[]
  partial?: string
  status?: CaptionsStatus
  action?: ReactNode
  footer?: ReactNode
  labels?: Partial<CaptionsPanelLabels>
}

const nearBottom = 24

function CaptionsPanel({
  lines,
  partial,
  status = "live",
  action,
  footer,
  labels,
  className,
  ...props
}: CaptionsPanelProps) {
  const l = { ...captionsPanelLabels, ...labels }
  const scroller = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const last = lines.at(-1)?.id
  useLayoutEffect(() => {
    const element = scroller.current
    if (element && stick.current && (last !== undefined || partial !== undefined)) {
      element.scrollTop = element.scrollHeight
    }
  }, [last, partial])
  const heading = useMemo(
    () => (
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <span className="min-w-0 truncate">{l.title}</span>
        {status !== "off" && (
          <Pill live={status === "live"} tone={status === "live" ? "ok" : "neutral"} size="sm">
            {status === "live" ? l.live : l.paused}
          </Pill>
        )}
      </span>
    ),
    [l.title, l.live, l.paused, status],
  )
  return (
    <Panel
      as="section"
      data-slot="captions-panel"
      title={heading}
      action={action}
      className={cn("grid-rows-[auto_minmax(0,1fr)_auto] gap-2", className)}
      {...props}
    >
      <div
        ref={scroller}
        data-slot="captions-panel-scroll"
        tabIndex={0}
        aria-label={l.history}
        role="group"
        className="min-h-24 min-w-0 overflow-y-auto rounded-md outline-hidden focus-visible:outline-2 focus-visible:outline-primary"
        onScroll={(event) => {
          const element = event.currentTarget
          stick.current = element.scrollHeight - element.scrollTop - element.clientHeight < nearBottom
        }}
      >
        <div role="log" aria-label={l.history} aria-live="polite" className="grid min-w-0 content-start gap-1.5">
          {lines.map((line) => (
            <p key={line.id} data-slot="captions-panel-line" className="min-w-0 text-base [overflow-wrap:anywhere]">
              {(line.source || line.time) && (
                <span className="me-2 text-xs text-muted-foreground tabular-nums">
                  {[line.time, line.source].filter(Boolean).join(" · ")}
                </span>
              )}
              <span dir="auto">{line.text}</span>
            </p>
          ))}
        </div>
        {lines.length === 0 && !partial && (
          <p data-slot="captions-panel-empty" className="text-sm text-muted-foreground">
            {l.empty}
          </p>
        )}
        {partial && (
          <p
            data-slot="captions-panel-partial"
            aria-hidden
            title={l.partial}
            className="min-w-0 text-base text-muted-foreground italic [overflow-wrap:anywhere]"
            dir="auto"
          >
            {partial}
          </p>
        )}
      </div>
      {footer && (
        <div data-slot="captions-panel-footer" className="min-w-0 text-xs text-muted-foreground">
          {footer}
        </div>
      )}
    </Panel>
  )
}

export { CaptionsPanel }
