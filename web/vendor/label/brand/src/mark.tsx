import { cn } from "cn"
import type { ComponentProps } from "react"
import { brandA11y } from "./a11y"
import { brandSize } from "./size"

export const POPCAN_MARK_PATHS = {
  rim: "M50 4A46 46 0 1 1 50 96A46 46 0 1 1 50 4ZM50 11A39 39 0 1 0 50 89A39 39 0 1 0 50 11Z",
  opening:
    "M35.39 30.88C35.39 35.39 36.29 38.09 39.45 38.54C41.7 38.82 43.51 37.64 44.86 37.01L55.14 37.01C56.49 37.64 58.3 38.82 60.55 38.54C63.71 38.09 64.61 35.39 64.61 30.88C64.61 24.88 58.61 18.56 50 18.56C41.39 18.56 35.39 24.88 35.39 30.88Z",
  tab: [
    "M35.72 67.7A14.28 15.3 0 0 0 64.28 67.7L64.28 49.1A14.28 15.3 0 0 0 35.72 49.1Z",
    "M41.3 46.58L41.3 50A8.7 8.7 0 0 0 58.7 50L58.7 46.58A1.77 1.77 0 0 0 55.16 46.58L55.16 50A5.16 5.16 0 0 1 44.84 50L44.84 46.58A1.77 1.77 0 0 0 41.3 46.58Z",
    "M50 47.8A2.2 2.2 0 1 0 50 52.2A2.2 2.2 0 1 0 50 47.8Z",
    "M40.5 64.5Q40.5 62 43 62L57 62Q59.5 62 59.5 64.5L59.5 66A9.5 13 0 0 1 40.5 66Z",
  ].join(""),
} as const

export const POPCAN_MARK_OPENING_TRANSFORM = "matrix(0.8 0 0 0.8 10 -0.288)"
export const POPCAN_TILE_RADIUS = 22.5
export const POPCAN_MARK_DEFAULT_SIZE = 24

export type PopcanMarkVariant = "plain" | "tile"

export interface PopcanMarkProps extends Omit<ComponentProps<"svg">, "children" | "width" | "height" | "viewBox"> {
  size?: number
  variant?: PopcanMarkVariant
  label?: string
  decorative?: boolean
}

export interface PopcanMarkLabels {
  label: string
}

export const popcanMarkLabels: PopcanMarkLabels = {
  label: "Popcan",
}

function PopcanMark({
  size,
  variant = "plain",
  label = popcanMarkLabels.label,
  decorative = false,
  className,
  ...props
}: PopcanMarkProps) {
  const px = brandSize(size, POPCAN_MARK_DEFAULT_SIZE)
  const tile = variant === "tile"
  return (
    <svg
      data-slot="popcan-mark"
      data-variant={variant}
      viewBox="0 0 100 100"
      width={px}
      height={px}
      fill="currentColor"
      focusable="false"
      className={cn("shrink-0", tile && "text-brand-foreground", className)}
      {...props}
      {...brandA11y(decorative, label)}
    >
      {tile && <rect width="100" height="100" rx={POPCAN_TILE_RADIUS} className="fill-brand" />}
      <path fillRule="evenodd" d={POPCAN_MARK_PATHS.rim} />
      <path d={POPCAN_MARK_PATHS.opening} transform={POPCAN_MARK_OPENING_TRANSFORM} />
      <path fillRule="evenodd" d={POPCAN_MARK_PATHS.tab} />
    </svg>
  )
}

export { PopcanMark }
