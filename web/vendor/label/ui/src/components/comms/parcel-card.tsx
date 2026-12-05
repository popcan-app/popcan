import { Package } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { Callout, type CalloutProps, type CalloutTone } from "../callout"
import { StepTrack, type StepTrackStep } from "../step-track"
import { previewText } from "./comms-format"

export type ParcelStatus = "moving" | "delivered" | "problem"

export type ParcelStep = StepTrackStep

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
        <StepTrack
          steps={steps}
          current={currentStep}
          complete={status === "delivered"}
          variant="dots"
          label={stepsLabel}
        />
        {note}
      </span>
    </Callout>
  )
}

export { ParcelCard }
