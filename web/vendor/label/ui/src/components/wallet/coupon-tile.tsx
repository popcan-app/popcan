import { Check } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { offerFill, type OfferColors } from "./offer-fill"

export const stretched =
  "outline-hidden after:absolute after:inset-0 after:rounded-[inherit] focus-visible:after:outline-2 focus-visible:after:-outline-offset-4 focus-visible:after:outline-current"

export interface CouponTileData extends OfferColors {
  id: string
  title: string
  text?: string
  head?: string
  image?: string
  until?: string
  state?: "off" | "turning" | "on"
}

export interface CouponTileProps extends Omit<ComponentProps<"div">, "children"> {
  coupon: CouponTileData
  onOpen: (id: string) => void
  onTurnOn?: (id: string) => void
  turnOnLabel?: string
  turnOnNameLabel?: (title: string) => string
  turningOnLabel?: string
  onLabel?: string
}

export interface CouponTileLabels {
  turnOnLabel: string
  turnOnNameLabel: (title: string) => string
  turningOnLabel: string
  onLabel: string
}

export const couponTileLabels: CouponTileLabels = {
  turnOnLabel: "Turn on",
  turnOnNameLabel: (title) => `Turn on ${title}`,
  turningOnLabel: "Turning on",
  onLabel: "On",
}

function CouponTile({
  coupon,
  onOpen,
  onTurnOn,
  turnOnLabel = couponTileLabels.turnOnLabel,
  turnOnNameLabel = couponTileLabels.turnOnNameLabel,
  turningOnLabel = couponTileLabels.turningOnLabel,
  onLabel = couponTileLabels.onLabel,
  className,
  style,
  ...props
}: CouponTileProps) {
  const fill = offerFill(coupon.id, coupon)
  const turning = coupon.state === "turning"
  return (
    <div
      data-slot="coupon-tile"
      data-state={coupon.state}
      style={{ ...fill.style, ...style }}
      className={cn(
        "relative isolate grid min-h-36.5 min-w-0 overflow-hidden rounded-xl",
        coupon.image ? "grid-cols-[minmax(0,1fr)_5.25rem]" : "grid-cols-[minmax(0,1fr)]",
        fill.className,
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 flex-col py-3.25 ps-3.5 pe-3">
        {coupon.head && (
          <b
            dir="auto"
            className="mb-1.25 line-clamp-2 text-2xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
          >
            {coupon.head}
          </b>
        )}
        <button
          type="button"
          onClick={() => onOpen(coupon.id)}
          className={cn("min-w-0 text-start text-sm leading-snug font-semibold", stretched)}
        >
          <span dir="auto" title={coupon.title} className="line-clamp-2 hyphens-auto [overflow-wrap:anywhere]">
            {coupon.title}
          </span>
        </button>
        {coupon.text && (
          <span dir="auto" title={coupon.text} className="line-clamp-1 text-xs [overflow-wrap:anywhere]">
            {coupon.text}
          </span>
        )}
        <div className="mt-auto flex min-w-0 flex-wrap items-center gap-x-2.25 gap-y-1 pt-2.5 text-xs">
          {(coupon.state === "off" || turning) && onTurnOn && (
            <Button
              size="sm"
              variant="flat"
              loading={turning}
              aria-label={turning ? turningOnLabel : turnOnNameLabel(coupon.title)}
              onClick={() => onTurnOn(coupon.id)}
              className="z-10 min-h-7 bg-paper px-2.5 text-paper-foreground max-md:min-h-9 max-md:px-3.5"
            >
              {turning ? turningOnLabel : turnOnLabel}
            </Button>
          )}
          {coupon.state === "on" && (
            <span
              data-look="milk"
              className="inline-flex items-center gap-1 rounded-full bg-paper px-2.5 py-0.5 font-semibold text-ok [&_svg]:size-3"
            >
              <Check aria-hidden />
              {onLabel}
            </span>
          )}
          {coupon.until && <span className="min-w-0">{coupon.until}</span>}
        </div>
      </div>
      {coupon.image && (
        <span className="m-2 ms-0 grid min-w-0 place-items-center overflow-hidden rounded-lg bg-picture">
          <img
            src={coupon.image}
            alt=""
            loading="lazy"
            decoding="async"
            referrerPolicy="no-referrer"
            draggable={false}
            className="max-h-24 w-full object-contain mix-blend-multiply"
          />
        </span>
      )}
    </div>
  )
}

export { CouponTile }
