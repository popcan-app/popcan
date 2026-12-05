import { AnimatePresence, motion, useIsPresent } from "motion/react"
import type { ComponentProps, Key, ReactNode } from "react"
import { cn } from "../lib/utils"
import { enterFade, exitFade } from "./presets"

export interface CrossfadeProps extends ComponentProps<"div"> {
  swapKey: Key
}

const shown = { opacity: 1, transition: enterFade }
const gone = { opacity: 0, transition: exitFade }

function CrossfadeItem({ children }: { children: ReactNode }) {
  const present = useIsPresent()
  return (
    <motion.div
      data-slot="crossfade-item"
      data-state={present ? "active" : "leaving"}
      aria-hidden={present ? undefined : true}
      inert={!present}
      initial={gone}
      animate={shown}
      exit={gone}
      className="col-start-1 row-start-1 min-w-0"
    >
      {children}
    </motion.div>
  )
}

function Crossfade({ swapKey, children, className, ...props }: CrossfadeProps) {
  return (
    <div data-slot="crossfade" className={cn("grid min-w-0 grid-cols-1", className)} {...props}>
      <AnimatePresence initial={false}>
        <CrossfadeItem key={swapKey}>{children}</CrossfadeItem>
      </AnimatePresence>
    </div>
  )
}

export { Crossfade }
