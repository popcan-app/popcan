import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import type { OfferColors } from "./offer-fill"
import { OfferPicture } from "./offer-tile"

export interface OfferRowData extends OfferColors {
  id: string
  title: string
  text?: string
  image?: string
  mark?: string
  value?: string
  oldPrice?: string
  when?: string
  ended?: boolean
}

export interface OfferRowProps extends Omit<ComponentProps<"div">, "children"> {
  offer: OfferRowData
  oldPriceLabel?: string
}

export interface OfferRowLabels {
  oldPriceLabel: string
}

export const offerRowLabels: OfferRowLabels = { oldPriceLabel: "instead of" }

function OfferRow({ offer: o, oldPriceLabel = offerRowLabels.oldPriceLabel, className, ...props }: OfferRowProps) {
  return (
    <div
      data-slot="offer-row"
      data-ended={o.ended ? "" : undefined}
      className={cn(
        "grid min-w-0 grid-cols-[4rem_minmax(0,1fr)_auto] items-center gap-3 py-2 text-sm",
        o.ended && "text-muted-foreground",
        className,
      )}
      {...props}
    >
      <OfferPicture
        id={o.id}
        image={o.image}
        mark={o.mark}
        color={o.color}
        paint={o.paint}
        size="row"
        aria-hidden
        className={o.ended ? "grayscale" : undefined}
      />
      <span className="grid min-w-0">
        <span dir="auto" title={o.title} className="truncate font-semibold">
          {o.title}
        </span>
        {o.text && (
          <span dir="auto" title={o.text} className="truncate text-xs text-muted-foreground">
            {o.text}
          </span>
        )}
      </span>
      <span className="grid max-w-44 min-w-0 justify-items-end text-end tabular-nums max-md:max-w-36">
        {(o.value || o.oldPrice) && (
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {o.value && (
              <b dir="auto" className="font-semibold">
                {o.value}
              </b>
            )}
            {o.oldPrice && (
              <span className="ms-1.5 text-muted-foreground">
                <span className="sr-only">{oldPriceLabel} </span>
                <s dir="auto">{o.oldPrice}</s>
              </span>
            )}
          </span>
        )}
        {o.when && <span className="text-xs text-muted-foreground">{o.when}</span>}
      </span>
    </div>
  )
}

export { OfferRow }
