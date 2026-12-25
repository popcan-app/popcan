import { cn } from "cn"
import type { ComponentProps } from "react"
import { brandA11y } from "./a11y"
import { brandSize } from "./size"

export const POPCAN_WORD = "popcan"
export const POPCAN_WORDMARK_DEFAULT_SIZE = 24

export interface PopcanWordmarkProps extends Omit<ComponentProps<"span">, "children"> {
  size?: number
  label?: string
  decorative?: boolean
}

export interface PopcanWordmarkLabels {
  label: string
}

export const popcanWordmarkLabels: PopcanWordmarkLabels = {
  label: "Popcan",
}

function PopcanWordmark({
  size,
  label = popcanWordmarkLabels.label,
  decorative = false,
  className,
  style,
  ...props
}: PopcanWordmarkProps) {
  const px = brandSize(size, POPCAN_WORDMARK_DEFAULT_SIZE)
  return (
    <span
      data-slot="popcan-wordmark"
      translate="no"
      className={cn(
        "inline-block shrink-0 font-heading leading-none font-semibold tracking-tight whitespace-nowrap select-none",
        className,
      )}
      style={{ fontSize: px, ...style }}
      {...props}
      {...brandA11y(decorative, label)}
    >
      {POPCAN_WORD}
    </span>
  )
}

export { PopcanWordmark }
