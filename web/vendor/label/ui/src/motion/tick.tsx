import { animate, motion, useMotionValue, useReducedMotionConfig, useTransform } from "motion/react"
import { useEffect, type ComponentProps } from "react"
import { cn } from "../lib/utils"
import { enterFade, formatTick, type TickFormat } from "./presets"
import { duration } from "./tokens"

const settle = { ...enterFade, duration: duration.slow }

export interface TickProps extends Omit<ComponentProps<"span">, "children">, TickFormat {
  value: number
  format?: (value: number) => string
}

function Tick({ value, format, decimals, group, className, ...props }: TickProps) {
  const show = (next: number) => (format ? format(next) : formatTick(next, { decimals, group }))
  const current = useMotionValue(value)
  const reduced = useReducedMotionConfig() ?? false
  const display = useTransform(current, show)

  useEffect(() => {
    if (reduced || !Number.isFinite(value) || !Number.isFinite(current.get())) {
      current.jump(value)
      return undefined
    }
    const running = animate(current, value, settle)
    return () => running.stop()
  }, [current, value, reduced])

  return (
    <span data-slot="tick" className={cn("inline-block min-w-0 tabular-nums", className)} {...props}>
      <motion.span aria-hidden data-slot="tick-display">
        {display}
      </motion.span>
      <span className="sr-only">{show(value)}</span>
    </span>
  )
}

export { Tick }
