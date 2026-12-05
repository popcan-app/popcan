import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { StatusDot } from "../status-dot"
import { type DeviceState, deviceStateDot, deviceStateLabels, isTransition } from "./device-state"

const tones = {
  asleep: "bg-muted text-muted-foreground",
  waking: "bg-ok-soft text-ok",
  online: "bg-ok-soft text-ok",
  sleeping: "bg-muted text-muted-foreground",
  failed: "bg-danger-soft text-danger",
} as const

export interface DeviceStatePillProps extends Omit<ComponentProps<"span">, "children"> {
  state: DeviceState
  label?: string
}

function DeviceStatePill({ state, label, className, ...props }: DeviceStatePillProps) {
  const text = label ?? deviceStateLabels[state]
  const moving = isTransition(state)
  return (
    <span
      data-slot="device-state-pill"
      data-state={state}
      aria-busy={moving || undefined}
      className={cn(
        "inline-flex max-w-full min-w-0 shrink-0 items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        tones[state],
        className,
      )}
      {...props}
    >
      <StatusDot status={deviceStateDot(state)} label={null} className={cn(moving && "motion-safe:animate-pulse")} />
      <span className="min-w-0 truncate" dir="auto" title={text}>
        {text}
      </span>
    </span>
  )
}

export { DeviceStatePill }
