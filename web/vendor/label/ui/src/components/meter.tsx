import { motion } from "motion/react"
import type { ComponentProps } from "react"
import { cn } from "../lib/utils"
import { spring } from "../motion/tokens"

const tones = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
} as const

export type MeterTone = keyof typeof tones

export function ratioOf(value: number, max: number): number {
  if (!Number.isFinite(value) || !Number.isFinite(max) || max <= 0) return 0
  return Math.min(1, Math.max(0, value / max))
}

export function toneFor(ratio: number, tone: MeterTone, thresholds?: { warn?: number; danger?: number }): MeterTone {
  if (thresholds?.danger !== undefined && ratio >= thresholds.danger) return "danger"
  if (thresholds?.warn !== undefined && ratio >= thresholds.warn) return "warn"
  return tone
}

interface BarProps extends Omit<ComponentProps<"div">, "children"> {
  value: number
  max?: number
  label: string
  valueText?: string
  tone?: MeterTone
}

function Bar({ ratio, tone, pulse }: { ratio: number; tone: MeterTone; pulse?: boolean }) {
  return (
    <motion.span
      initial={false}
      animate={{ scaleX: ratio }}
      transition={spring.ui}
      className={cn(
        "block h-full origin-left rounded-full rtl:origin-right",
        tones[tone],
        pulse && "opacity-60 motion-safe:animate-pulse",
      )}
    />
  )
}

const track = "block h-1 w-full min-w-0 overflow-hidden rounded-full bg-muted"

export interface MeterProps extends BarProps {
  thresholds?: { warn?: number; danger?: number }
}

function Meter({ value, max = 100, label, valueText, tone = "primary", thresholds, className, ...props }: MeterProps) {
  const ratio = ratioOf(value, max)
  const shownTone = toneFor(ratio, tone, thresholds)
  return (
    <div
      data-slot="meter"
      data-tone={shownTone}
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={max > 0 ? max : 0}
      aria-valuenow={ratio * (max > 0 ? max : 0)}
      aria-valuetext={valueText}
      className={cn(track, className)}
      {...props}
    >
      <Bar ratio={ratio} tone={shownTone} />
    </div>
  )
}

export interface ProgressProps extends Omit<BarProps, "value"> {
  value: number | null
}

function Progress({ value, max = 100, label, valueText, tone = "primary", className, ...props }: ProgressProps) {
  const indeterminate = value === null
  const ratio = indeterminate ? 1 : ratioOf(value, max)
  return (
    <div
      data-slot="progress"
      data-state={indeterminate ? "indeterminate" : "determinate"}
      role="progressbar"
      aria-label={label}
      aria-valuemin={indeterminate ? undefined : 0}
      aria-valuemax={indeterminate ? undefined : max}
      aria-valuenow={indeterminate ? undefined : ratio * max}
      aria-valuetext={valueText}
      className={cn(track, className)}
      {...props}
    >
      <Bar ratio={ratio} tone={tone} pulse={indeterminate} />
    </div>
  )
}

export { Meter, Progress }
