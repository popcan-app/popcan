import { motion } from "motion/react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import { ratioOf } from "../meter"
import { ringGeometry } from "./engagement-format"

const sizes = {
  sm: { box: 48, stroke: 5, number: "text-base", caption: "text-2xs" },
  md: { box: 72, stroke: 6, number: "text-xl", caption: "text-2xs" },
  lg: { box: 96, stroke: 8, number: "text-2xl", caption: "text-2xs" },
} as const

const tones = {
  primary: "stroke-primary",
  agent: "stroke-agent",
  ok: "stroke-ok",
  brand: "stroke-brand",
} as const

export interface LevelRingProps extends Omit<ComponentProps<"div">, "children"> {
  level: number
  value: number
  max: number
  label: string
  valueText?: string
  caption?: string
  size?: keyof typeof sizes
  tone?: keyof typeof tones
}

function LevelRing({
  level,
  value,
  max,
  label,
  valueText,
  caption,
  size = "md",
  tone = "primary",
  className,
  ...props
}: LevelRingProps) {
  const spec = sizes[size]
  const ratio = ratioOf(value, max)
  const { radius, circumference, offset } = ringGeometry(spec.box, spec.stroke, ratio)
  const safeMax = Number.isFinite(max) && max > 0 ? max : 0
  const shownLevel = Number.isFinite(level) ? Math.max(0, Math.trunc(level)) : 0
  const center = spec.box / 2
  return (
    <div
      data-slot="level-ring"
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={safeMax}
      aria-valuenow={ratio * safeMax}
      aria-valuetext={valueText}
      className={cn("relative grid shrink-0 place-items-center", className)}
      style={{ width: spec.box, height: spec.box }}
      {...props}
    >
      <svg
        aria-hidden
        viewBox={`0 0 ${spec.box} ${spec.box}`}
        className="absolute inset-0 size-full -rotate-90 rtl:-scale-x-100 rtl:rotate-90"
      >
        <circle cx={center} cy={center} r={radius} fill="none" strokeWidth={spec.stroke} className="stroke-muted" />
        <motion.circle
          cx={center}
          cy={center}
          r={radius}
          fill="none"
          strokeWidth={spec.stroke}
          strokeLinecap="round"
          strokeDasharray={circumference}
          initial={false}
          animate={{ strokeDashoffset: offset, opacity: ratio > 0 ? 1 : 0 }}
          transition={spring.ui}
          className={tones[tone]}
        />
      </svg>
      <span aria-hidden className="relative grid min-w-0 justify-items-center leading-none">
        <span className={cn("font-semibold tabular-nums", spec.number)}>{shownLevel}</span>
        {caption && (
          <span
            dir="auto"
            title={caption}
            className={cn("mt-0.5 max-w-full truncate text-muted-foreground", spec.caption)}
            style={{ maxWidth: spec.box - spec.stroke * 3 }}
          >
            {caption}
          </span>
        )}
      </span>
    </div>
  )
}

export { LevelRing }
