import { MotionConfig } from "motion/react"
import type { ReactNode } from "react"
import { spring } from "./tokens"

export const reducedMotionModes = ["user", "always", "never"] as const

export type ReducedMotion = (typeof reducedMotionModes)[number]

export interface MotionProviderProps {
  children: ReactNode
  reducedMotion?: ReducedMotion
}

export function MotionProvider({ children, reducedMotion = "user" }: MotionProviderProps) {
  return (
    <MotionConfig reducedMotion={reducedMotion} transition={spring.ui}>
      {children}
    </MotionConfig>
  )
}
