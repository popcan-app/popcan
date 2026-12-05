import { Check, Package } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Callout, type CalloutProps, type CalloutTone } from "../callout"
import { clampStep } from "./cards-format"
import { previewText } from "./comms-format"

export type ParcelStatus = "moving" | "delivered" | "problem"

export interface ParcelStep {
  id: string
  label: string
  time?: string
}

const toneOf: Record<ParcelStatus, CalloutTone> = {
  moving: "warn",
  delivered: "success",
  problem: "danger",
}

const packageIcon = <Package />

export interface ParcelCardProps extends Omit<CalloutProps, "title" | "tone" | "icon" | "titleStyle" | "children"> {
  carrier: string
  trackingId: string
  steps: readonly ParcelStep[]
  currentStep: number
  status?: ParcelStatus
  eta?: string
  stepsLabel?: string
  note?: ReactNode
}

export interface ParcelCardLabels {
  stepsLabel: string
}

export const parcelCardLabels: ParcelCardLabels = {
  stepsLabel: "Delivery progress",
}

function ParcelCard({
  carrier,
  trackingId,
  steps,
  currentStep,
  status = "moving",
  eta,
  stepsLabel = parcelCardLabels.stepsLabel,
  note,
  className,
  ...props
}: ParcelCardProps) {
  const id = previewText(trackingId, 80)
  const current = clampStep(currentStep, steps.length)
  const title = useMemo(
    () => (
      <span dir="ltr" className="block truncate" title={id}>
        {id}
      </span>
    ),
    [id],
  )
  return (
    <Callout
      data-slot="parcel-card"
      data-status={status}
      tone={toneOf[status]}
      icon={packageIcon}
      titleStyle="mono"
      title={title}
      className={className}
      {...props}
    >
      <span className="grid min-w-0 gap-1.5">
        <span className="flex min-w-0 flex-wrap items-center gap-x-1.5">
          <span className="min-w-0 truncate" title={carrier}>
            {carrier}
          </span>
          {eta && (
            <>
              <span aria-hidden>·</span>
              <span data-slot="parcel-card-eta" className="min-w-0 tabular-nums">
                {eta}
              </span>
            </>
          )}
        </span>
        {steps.length > 0 && (
          <ol aria-label={stepsLabel} className="flex min-w-0 flex-wrap items-center gap-x-1 gap-y-1">
            {steps.map((step, index) => {
              const done = index < current || (status === "delivered" && index === current)
              const here = index === current
              return (
                <li
                  key={step.id}
                  data-slot="parcel-card-step"
                  data-done={done || undefined}
                  aria-current={here ? "step" : undefined}
                  className="flex min-w-0 items-center gap-1"
                >
                  {index > 0 && (
                    <span
                      aria-hidden
                      className={cn("h-px w-3 shrink-0", index <= current ? "bg-current" : "bg-border")}
                    />
                  )}
                  <span
                    aria-hidden
                    className={cn(
                      "grid size-3.5 shrink-0 place-items-center rounded-full [&_svg]:size-2.5",
                      done ? "bg-current" : here ? "ring-2 ring-current" : "ring-1 ring-border",
                    )}
                  >
                    {done && <Check className="text-surface" />}
                  </span>
                  <span
                    className={cn("min-w-0 truncate", here ? "font-semibold text-foreground" : "text-muted-foreground")}
                    title={step.time ? `${step.label} · ${step.time}` : step.label}
                  >
                    {step.label}
                  </span>
                </li>
              )
            })}
          </ol>
        )}
        {note}
      </span>
    </Callout>
  )
}

export { ParcelCard }
