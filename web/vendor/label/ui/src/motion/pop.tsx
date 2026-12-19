import { animate, motion, useMotionValue, useReducedMotionConfig, type HTMLMotionProps } from "motion/react"
import { useEffect, useRef, type Key } from "react"
import { cn } from "../lib/utils"
import { spring } from "./tokens"

export interface PopProps extends Omit<HTMLMotionProps<"span">, "animate" | "initial" | "exit"> {
  popKey: Key | null | undefined
  from?: number
}

export function popStart(from: number | undefined): number {
  if (from === undefined || !Number.isFinite(from)) return 0.85
  return Math.min(1.2, Math.max(0.5, from))
}

function Pop({ popKey, from, className, style, ...props }: PopProps) {
  const scale = useMotionValue(1)
  const reduced = useReducedMotionConfig() ?? false
  const last = useRef(popKey)
  const start = popStart(from)

  useEffect(() => {
    if (last.current === popKey) return undefined
    last.current = popKey
    if (reduced) return undefined
    scale.jump(start)
    const running = animate(scale, 1, spring.pop)
    return () => {
      running.stop()
      scale.jump(1)
    }
  }, [popKey, reduced, scale, start])

  return (
    <motion.span
      data-slot="pop"
      className={cn("inline-flex min-w-0", className)}
      style={{ ...style, scale }}
      {...props}
    />
  )
}

export { Pop }
