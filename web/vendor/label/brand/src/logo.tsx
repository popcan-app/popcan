import { cn } from "cn"
import type { ComponentProps } from "react"
import { PopcanMark, type PopcanMarkVariant } from "./mark"
import { brandA11y } from "./a11y"
import { brandSize } from "./size"
import { PopcanWordmark } from "./wordmark"

export const POPCAN_LOGO_DEFAULT_SIZE = 32

export type PopcanLogoOrientation = "horizontal" | "stacked"

export interface PopcanLogoProps extends Omit<ComponentProps<"span">, "children"> {
  size?: number
  orientation?: PopcanLogoOrientation
  variant?: PopcanMarkVariant
  label?: string
  decorative?: boolean
}

export interface PopcanLogoLabels {
  label: string
}

export const popcanLogoLabels: PopcanLogoLabels = {
  label: "Popcan",
}

export function logoMetrics(size: number, orientation: PopcanLogoOrientation) {
  const stacked = orientation === "stacked"
  return {
    mark: size,
    word: Math.max(1, Math.round(size * (stacked ? 0.42 : 0.8))),
    gap: Math.round(size * (stacked ? 0.16 : 0.28)),
  }
}

function PopcanLogo({
  size,
  orientation = "horizontal",
  variant = "plain",
  label = popcanLogoLabels.label,
  decorative = false,
  className,
  style,
  ...props
}: PopcanLogoProps) {
  const metrics = logoMetrics(brandSize(size, POPCAN_LOGO_DEFAULT_SIZE), orientation)
  return (
    <span
      data-slot="popcan-logo"
      data-orientation={orientation}
      className={cn("inline-flex max-w-full shrink-0 items-center", orientation === "stacked" && "flex-col", className)}
      style={{ gap: metrics.gap, ...style }}
      {...props}
      {...brandA11y(decorative, label)}
    >
      <PopcanMark decorative size={metrics.mark} variant={variant} />
      <PopcanWordmark decorative size={metrics.word} />
    </span>
  )
}

export { PopcanLogo }
