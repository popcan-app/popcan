import { Check } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

export const maxSteps = 32

export function clampStep(step: number, count: number): number {
  if (count <= 0 || !Number.isFinite(step)) return -1
  return Math.min(count - 1, Math.max(0, Math.floor(step)))
}

export interface StepTrackStep {
  id: string
  label: string
  time?: string
}

export type StepTrackVariant = "bars" | "dots"

export interface StepTrackProps extends Omit<ComponentProps<"ol">, "children"> {
  steps: readonly StepTrackStep[]
  current: number
  label?: string
  complete?: boolean
  variant?: StepTrackVariant
  doneLabel?: string
}

export interface StepTrackLabels {
  label: string
  doneLabel: string
}

export const stepTrackLabels: StepTrackLabels = {
  label: "Progress",
  doneLabel: "done",
}

function StepTrack({
  steps,
  current,
  label = stepTrackLabels.label,
  complete = false,
  variant = "bars",
  doneLabel = stepTrackLabels.doneLabel,
  className,
  ...props
}: StepTrackProps) {
  const shown = steps.slice(0, maxSteps)
  const here = clampStep(current, shown.length)
  if (shown.length === 0) return null
  return (
    <ol
      data-slot="step-track"
      data-variant={variant}
      aria-label={label}
      className={cn(
        variant === "bars"
          ? "grid min-w-0 grid-cols-[repeat(auto-fit,minmax(5rem,1fr))] gap-2"
          : "flex min-w-0 flex-wrap items-center gap-1",
        className,
      )}
      {...props}
    >
      {shown.map((step, index) => {
        const done = index < here || (complete && index === here)
        const active = index === here && !complete
        const title = step.time ? `${step.label} · ${step.time}` : step.label
        const text = (
          <span
            className={cn(
              "min-w-0 truncate",
              variant === "bars" && "text-xs",
              (variant === "bars" ? index <= here : index === here) ? "text-foreground" : "text-muted-foreground",
              index === here && "font-semibold",
            )}
            dir="auto"
            title={title}
          >
            {step.label}
            {done && <span className="sr-only">, {doneLabel}</span>}
          </span>
        )
        if (variant === "bars") {
          return (
            <li
              key={step.id}
              data-slot="step-track-step"
              data-done={done || undefined}
              aria-current={index === here ? "step" : undefined}
              className="grid min-w-0 gap-1.5"
            >
              <span
                aria-hidden
                className={cn(
                  "h-1.5 rounded-full",
                  done ? "bg-ok" : active ? "animate-live-pulse bg-agent" : "bg-muted",
                )}
              />
              {text}
            </li>
          )
        }
        return (
          <li
            key={step.id}
            data-slot="step-track-step"
            data-done={done || undefined}
            aria-current={index === here ? "step" : undefined}
            className="flex min-w-0 items-center gap-1"
          >
            {index > 0 && (
              <span aria-hidden className={cn("h-px w-3 shrink-0", index <= here ? "bg-current" : "bg-border")} />
            )}
            <span
              aria-hidden
              className={cn(
                "grid size-3.5 shrink-0 place-items-center rounded-full [&_svg]:size-2.5",
                done ? "bg-current" : index === here ? "ring-2 ring-current" : "ring-1 ring-border",
              )}
            >
              {done && <Check className="text-surface" />}
            </span>
            {text}
          </li>
        )
      })}
    </ol>
  )
}

export { StepTrack }
