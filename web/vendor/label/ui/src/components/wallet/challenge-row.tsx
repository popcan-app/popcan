import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Meter } from "../meter"
import { stretched } from "./coupon-tile"
import type { OfferColors } from "./offer-fill"
import { OfferPicture } from "./offer-tile"

export interface ChallengeRowData extends OfferColors {
  id: string
  title: string
  text?: string
  image?: string
  progress?: number
  reward?: string
  unit?: string
  until?: string
}

export interface ChallengeRowProps extends Omit<ComponentProps<"div">, "children"> {
  challenge: ChallengeRowData
  onOpen: (id: string) => void
  progressLabel?: (title: string) => string
}

export interface ChallengeRowLabels {
  progressLabel: (title: string) => string
}

export const challengeRowLabels: ChallengeRowLabels = { progressLabel: (title) => `Progress of ${title}` }

function ChallengeRow({
  challenge,
  onOpen,
  progressLabel = challengeRowLabels.progressLabel,
  className,
  ...props
}: ChallengeRowProps) {
  const c = challenge
  return (
    <div
      data-slot="challenge-row"
      className={cn(
        "relative grid min-w-0 items-center gap-x-4 py-3 max-md:gap-x-3",
        c.image ? "grid-cols-[4.75rem_minmax(0,1fr)_auto]" : "grid-cols-[minmax(0,1fr)_auto]",
        className,
      )}
      {...props}
    >
      {c.image && <OfferPicture id={c.id} image={c.image} size="row" className="h-14.5 w-19" />}
      <div className="grid min-w-0 gap-1.25">
        <button
          type="button"
          onClick={() => onOpen(c.id)}
          className={cn("min-w-0 rounded-md text-start text-sm font-semibold", stretched)}
        >
          <span dir="auto" title={c.title} className="line-clamp-2 [overflow-wrap:anywhere]">
            {c.title}
          </span>
        </button>
        {c.progress !== undefined && (
          <Meter value={c.progress} label={progressLabel(c.title)} tone="ok" className="max-w-95" />
        )}
        {c.text && (
          <span dir="auto" className="line-clamp-2 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {c.text}
          </span>
        )}
      </div>
      <div className="grid max-w-40 min-w-0 justify-items-end text-end text-xs text-muted-foreground tabular-nums">
        {c.reward && <b className="text-lg leading-tight font-semibold text-foreground">{c.reward}</b>}
        {c.unit && <span>{c.unit}</span>}
        {c.until && <span>{c.until}</span>}
      </div>
    </div>
  )
}

export { ChallengeRow }
