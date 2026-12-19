import {
  animate,
  motion,
  useMotionValue,
  useReducedMotionConfig,
  type AnimationPlaybackControls,
  type HTMLMotionProps,
} from "motion/react"
import { useEffect, useRef, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { spring } from "./tokens"

export interface AutoHeightProps extends Omit<HTMLMotionProps<"div">, "children" | "animate" | "initial" | "exit"> {
  children?: ReactNode
  contentClassName?: string
}

export function measuredHeight(
  entry: { borderBoxSize?: ReadonlyArray<{ blockSize: number }> } | undefined,
): number | null {
  const size = entry?.borderBoxSize?.[0]?.blockSize
  if (size === undefined || !Number.isFinite(size) || size < 0) return null
  return size
}

function AutoHeight({ children, className, contentClassName, style, ...props }: AutoHeightProps) {
  const height = useMotionValue<number | string>("auto")
  const content = useRef<HTMLDivElement>(null)
  const reduced = useReducedMotionConfig() ?? false

  useEffect(() => {
    const node = content.current
    if (!node || typeof ResizeObserver === "undefined") return undefined
    let measured = false
    let running: AnimationPlaybackControls | undefined
    const observer = new ResizeObserver((entries) => {
      const next = measuredHeight(entries[0])
      if (next === null) return
      running?.stop()
      if (!measured || reduced) {
        measured = true
        height.jump(next)
        return
      }
      running = animate(height, next, spring.ui)
    })
    observer.observe(node)
    return () => {
      observer.disconnect()
      running?.stop()
    }
  }, [height, reduced])

  return (
    <motion.div
      data-slot="auto-height"
      className={cn("min-w-0 overflow-hidden", className)}
      style={{ ...style, height }}
      {...props}
    >
      <div ref={content} data-slot="auto-height-content" className={cn("flow-root min-w-0", contentClassName)}>
        {children}
      </div>
    </motion.div>
  )
}

export { AutoHeight }
