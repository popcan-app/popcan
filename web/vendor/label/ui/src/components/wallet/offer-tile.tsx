import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { offerFill, type OfferColors } from "./offer-fill"

export interface OfferPictureProps extends Omit<ComponentProps<"span">, "children" | "color">, OfferColors {
  id: string
  image?: string
  mark?: string
  fallback?: string
  personalLabel?: string
  size?: "row" | "tile" | "dialog"
}

function OfferPicture({
  id,
  image,
  mark,
  fallback,
  personalLabel,
  color,
  paint,
  size = "tile",
  className,
  style,
  ...props
}: OfferPictureProps) {
  const fill = image ? undefined : offerFill(id, { color, paint })
  const big = mark || fallback
  return (
    <span
      data-slot="offer-picture"
      data-image={image ? "" : undefined}
      style={{ ...fill?.style, ...style }}
      className={cn(
        "relative isolate grid min-w-0 shrink-0 place-items-center overflow-hidden",
        size === "row" ? "h-12 w-16 rounded-lg" : size === "dialog" ? "h-54 w-full" : "aspect-[4/3] w-full",
        fill ? fill.className : "bg-picture text-paper-foreground",
        className,
      )}
      {...props}
    >
      {image ? (
        <img
          src={image}
          alt=""
          loading="lazy"
          decoding="async"
          referrerPolicy="no-referrer"
          draggable={false}
          className={cn(
            "absolute inset-0 -z-10 size-full object-contain mix-blend-multiply",
            size !== "row" && "p-[7%]",
          )}
        />
      ) : (
        big && (
          <b
            dir="auto"
            className={cn(
              "line-clamp-3 max-w-full px-2 text-center font-semibold tracking-tight text-balance hyphens-auto [overflow-wrap:anywhere]",
              size === "row" ? "px-1 text-xs" : mark ? "text-3xl" : "text-lg leading-tight",
            )}
          >
            {big}
          </b>
        )
      )}
      {size !== "row" && ((image && mark) || personalLabel) && (
        <span className="absolute inset-x-2.25 top-2.25 flex min-w-0 flex-wrap items-start gap-1.5">
          {image && mark && (
            <b
              dir="auto"
              className={cn(
                "max-w-full truncate rounded-md bg-paper-foreground font-semibold text-paper tabular-nums",
                size === "dialog" ? "px-2.75 py-1 text-xl" : "px-2 py-0.5 text-sm",
              )}
            >
              {mark}
            </b>
          )}
          {personalLabel && (
            <span className="ms-auto max-w-full truncate rounded-md bg-paper px-2 py-0.5 text-xs leading-5 font-semibold text-paper-foreground">
              {personalLabel}
            </span>
          )}
        </span>
      )}
    </span>
  )
}

export interface OfferTileData extends OfferColors {
  id: string
  title: string
  text?: string
  image?: string
  mark?: string
  fallback?: string
  price?: string
  unit?: string
  oldPrice?: string
  until?: string
  status?: string
  personal?: boolean
}

export interface OfferTileProps extends Omit<ComponentProps<"button">, "children"> {
  offer: OfferTileData
  personalLabel?: string
  oldPriceLabel?: string
}

export interface OfferTileLabels {
  personalLabel: string
  oldPriceLabel: string
}

export const offerTileLabels: OfferTileLabels = { personalLabel: "For you", oldPriceLabel: "instead of" }

function OfferTile({
  offer,
  personalLabel = offerTileLabels.personalLabel,
  oldPriceLabel = offerTileLabels.oldPriceLabel,
  className,
  ...props
}: OfferTileProps) {
  return (
    <button
      type="button"
      data-slot="offer-tile"
      className={cn(
        "flex size-full min-w-0 flex-col overflow-hidden rounded-xl bg-surface-2 text-start text-foreground outline-hidden",
        "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        className,
      )}
      {...props}
    >
      <OfferPicture
        id={offer.id}
        image={offer.image}
        mark={offer.mark}
        fallback={offer.fallback}
        color={offer.color}
        paint={offer.paint}
        personalLabel={offer.personal ? personalLabel : undefined}
      />
      <span className="flex w-full min-w-0 flex-1 flex-col gap-px px-3.25 pt-2.75 pb-3.25">
        <span
          dir="auto"
          title={offer.title}
          className="line-clamp-2 min-w-0 text-sm leading-snug font-semibold hyphens-auto [overflow-wrap:anywhere]"
        >
          {offer.title}
        </span>
        {offer.text && (
          <span
            dir="auto"
            className="line-clamp-1 min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
            title={offer.text}
          >
            {offer.text}
          </span>
        )}
        <span className="mt-auto flex min-w-0 flex-wrap items-baseline gap-x-1.75 pt-2.25 tabular-nums">
          {offer.price && (
            <b
              dir="auto"
              className="min-w-0 text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
            >
              {offer.price}
            </b>
          )}
          {offer.unit && <span className="min-w-0 text-xs text-muted-foreground">{offer.unit}</span>}
          {offer.oldPrice && (
            <span className="min-w-0 text-sm text-muted-foreground">
              <span className="sr-only">{oldPriceLabel} </span>
              <s dir="auto">{offer.oldPrice}</s>
            </span>
          )}
          {offer.until && (
            <span className="ms-auto min-w-0 text-xs text-muted-foreground max-md:ms-0 max-md:basis-full">
              {offer.until}
            </span>
          )}
        </span>
        {offer.status && <span className="min-w-0 text-xs font-medium text-ok">{offer.status}</span>}
      </span>
    </button>
  )
}

export { OfferPicture, OfferTile }
