import { LayoutGroup, motion, useReducedMotionConfig, type HTMLMotionProps } from "motion/react"
import { useId, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { instant } from "./presets"
import { spring } from "./tokens"

export interface IndicatorGroupProps {
  children: ReactNode
}

function IndicatorGroup({ children }: IndicatorGroupProps) {
  return <LayoutGroup id={useId()}>{children}</LayoutGroup>
}

export interface IndicatorProps extends Omit<HTMLMotionProps<"span">, "layoutId" | "children"> {
  active: boolean
  name?: string
}

function Indicator({ active, name = "indicator", transition, className, ...props }: IndicatorProps) {
  const reduced = useReducedMotionConfig() ?? false
  if (!active) return null
  return (
    <motion.span
      data-slot="indicator"
      aria-hidden
      layoutId={name}
      transition={reduced ? instant : (transition ?? spring.indicator)}
      className={cn("pointer-events-none absolute inset-0 -z-10 rounded-md bg-selected", className)}
      {...props}
    />
  )
}

export { Indicator, IndicatorGroup }
