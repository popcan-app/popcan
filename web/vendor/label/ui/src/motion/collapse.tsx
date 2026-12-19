import { AnimatePresence, motion, useIsPresent, useReducedMotionConfig, type HTMLMotionProps } from "motion/react"
import { cn } from "../lib/utils"
import { collapsed, collapseMotion } from "./presets"

export interface CollapseProps extends Omit<HTMLMotionProps<"div">, "initial" | "animate" | "exit" | "variants"> {
  open: boolean
  keepMounted?: boolean
}

type PanelProps = Omit<CollapseProps, "keepMounted"> & Pick<HTMLMotionProps<"div">, "initial" | "exit">

function Panel({ open, className, initial = false, ...props }: PanelProps) {
  const { animate, transition } = collapseMotion(open, useReducedMotionConfig() ?? false)
  return (
    <motion.div
      data-slot="collapse"
      data-state={open ? "open" : "closed"}
      aria-hidden={open ? undefined : true}
      inert={!open}
      initial={initial}
      animate={animate}
      transition={transition}
      className={cn("min-w-0 overflow-hidden", className)}
      {...props}
    />
  )
}

function PresentPanel(props: Omit<CollapseProps, "keepMounted" | "open">) {
  const present = useIsPresent()
  return <Panel open={present} initial={collapsed} exit={collapsed} {...props} />
}

function Collapse({ open, keepMounted = false, ...props }: CollapseProps) {
  if (keepMounted) return <Panel open={open} {...props} />
  return <AnimatePresence initial={false}>{open && <PresentPanel key="collapse" {...props} />}</AnimatePresence>
}

export { Collapse }
