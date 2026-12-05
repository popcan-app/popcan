import { MotionConfig } from "motion/react"
import type { ReactNode } from "react"
import { spring } from "./tokens"

export interface MotionProviderProps {
  children: ReactNode
}

export function MotionProvider({ children }: MotionProviderProps) {
  return (
    <MotionConfig reducedMotion="user" transition={spring.ui}>
      {children}
    </MotionConfig>
  )
}
