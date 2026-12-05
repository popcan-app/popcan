import { AnimatePresence, motion, useReducedMotion, type HTMLMotionProps } from "motion/react"
import { cn } from "../lib/utils"
import { presenceMotion, type PresencePreset } from "./presets"

export interface PresenceProps extends Omit<HTMLMotionProps<"div">, "initial" | "animate" | "exit" | "variants"> {
  show: boolean
  preset?: PresencePreset
  animateOnMount?: boolean
}

function Presence({ show, preset = "fade", animateOnMount = false, className, children, ...props }: PresenceProps) {
  const motionProps = presenceMotion(preset, useReducedMotion() ?? false)
  return (
    <AnimatePresence initial={animateOnMount}>
      {show && (
        <motion.div
          key="presence"
          data-slot="presence"
          className={cn("min-w-0", className)}
          {...motionProps}
          {...props}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>
  )
}

export { Presence }
