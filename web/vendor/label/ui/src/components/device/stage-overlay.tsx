import { CircleAlert, LoaderCircle, Moon, Power, RotateCw } from "lucide-react"
import { AnimatePresence, motion } from "motion/react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { duration } from "../../motion/tokens"
import { Button } from "../button"

export type StageOverlayState = "waking" | "asleep" | "sleeping" | "failed" | "connecting" | "reconnecting" | "live"

export interface StageOverlayLabels {
  title: Record<Exclude<StageOverlayState, "live">, string>
  wakeLabel: string
  retryLabel: string
}

export const stageOverlayLabels: StageOverlayLabels = {
  title: {
    waking: "Waking up",
    asleep: "Asleep",
    sleeping: "Going to sleep",
    failed: "Couldn't start the device",
    connecting: "Connecting",
    reconnecting: "Reconnecting",
  },
  wakeLabel: "Wake",
  retryLabel: "Retry",
}

export interface StageOverlayProps extends Omit<ComponentProps<"div">, "title" | "children"> {
  state: StageOverlayState
  title?: ReactNode
  description?: ReactNode
  error?: ReactNode
  onWake?: () => void
  wakeLabel?: string
  onRetry?: () => void
  retryLabel?: string
  retrying?: boolean
}

const scrimStates = new Set<StageOverlayState>(["reconnecting", "sleeping"])

const enter = { opacity: 1, transition: { duration: duration.base } }
const leave = { opacity: 0, transition: { duration: duration.fast } }

function StateIcon({ state }: { state: StageOverlayState }) {
  if (state === "asleep") return <Power aria-hidden />
  if (state === "failed") return <CircleAlert aria-hidden className="text-danger" />
  if (state === "sleeping") return <Moon aria-hidden />
  return <LoaderCircle aria-hidden className="motion-safe:animate-spin" />
}

function StageOverlay({
  state,
  title,
  description,
  error,
  onWake,
  wakeLabel = stageOverlayLabels.wakeLabel,
  onRetry,
  retryLabel = stageOverlayLabels.retryLabel,
  retrying = false,
  className,
  ...props
}: StageOverlayProps) {
  const live = state === "live"
  const heading = live ? null : (title ?? stageOverlayLabels.title[state])
  return (
    <div
      data-slot="stage-overlay"
      data-state={state}
      className={cn("pointer-events-none absolute inset-0 z-10 grid min-w-0 grid-cols-1 grid-rows-1", className)}
      {...props}
    >
      <AnimatePresence initial={false}>
        {!live && (
          <motion.div
            key={state}
            initial={leave}
            animate={enter}
            exit={leave}
            data-slot="stage-overlay-panel"
            className={cn(
              "pointer-events-auto col-start-1 row-start-1 grid size-full min-w-0 place-items-center p-4 text-center",
              scrimStates.has(state) ? "bg-scrim" : "bg-bezel",
            )}
          >
            <div className="grid max-w-full min-w-0 justify-items-center gap-1.5 text-stage-foreground/70 [&_svg]:size-5">
              <StateIcon state={state} />
              <div
                data-slot="stage-overlay-message"
                aria-hidden
                className="grid min-w-0 justify-items-center gap-1 [overflow-wrap:anywhere]"
              >
                <p className="min-w-0 text-[length:calc(var(--text-base)*1.07)] font-semibold text-stage-foreground">
                  {heading}
                </p>
                {description && <p className="min-w-0 text-sm text-stage-foreground/70">{description}</p>}
                {state === "failed" && error && (
                  <p data-slot="stage-overlay-error" className="min-w-0 text-sm text-stage-foreground/70" dir="auto">
                    {error}
                  </p>
                )}
              </div>
              {state === "asleep" && onWake && (
                <Button variant="primary" className="mt-2" onClick={onWake}>
                  {wakeLabel}
                </Button>
              )}
              {state === "failed" && onRetry && (
                <Button className="mt-2" loading={retrying} onClick={onRetry}>
                  {!retrying && <RotateCw aria-hidden />}
                  {retryLabel}
                </Button>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
      <p
        data-slot="stage-overlay-status"
        role="status"
        aria-live="polite"
        aria-atomic
        className="sr-only col-start-1 row-start-1"
      >
        {heading && <span>{heading}</span>}
        {!live && description && <span> {description}</span>}
        {state === "failed" && error && <span> {error}</span>}
      </p>
    </div>
  )
}

export { StageOverlay }
