import { Hand, Sparkles } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { agentName, badgeText, type StageDriver } from "./device-state"

export interface StageBadgeLabels {
  activity: string
  you: string
  agent: (agent: string, activity: string) => string
}

export const stageBadgeLabels: StageBadgeLabels = {
  activity: "is tapping",
  you: "You are in control",
  agent: (agent, activity) => (agent ? `Agent · ${agent} ${activity}` : `Agent ${activity}`),
}

export interface StageBadgeProps extends Omit<ComponentProps<"div">, "children"> {
  driver: StageDriver
  agent?: string
  activity?: string
  outline?: boolean
  action?: ReactNode
  children?: ReactNode
  labels?: Partial<StageBadgeLabels>
}

function StageBadge({
  driver,
  agent,
  activity,
  outline = true,
  action,
  className,
  children,
  labels,
  ...props
}: StageBadgeProps) {
  const l = { ...stageBadgeLabels, ...labels }
  const text = badgeText(driver, agentName(agent), activity ?? l.activity, l)
  return (
    <div
      data-slot="stage-badge"
      data-driver={driver}
      className={cn(
        "flex min-h-8 max-w-full min-w-0 items-center gap-2 rounded-full bg-glass py-1 ps-2.5 text-xs font-medium whitespace-nowrap shadow-float backdrop-blur-glass",
        driver === "agent" ? "text-agent" : "text-foreground",
        action ? "pe-1.5" : "pe-2.5",
        outline && (driver === "agent" ? "inset-ring-[1.5px] inset-ring-agent/60" : "inset-ring inset-ring-border/70"),
        className,
      )}
      {...props}
    >
      {driver === "agent" ? (
        <Sparkles aria-hidden className="size-3.5 shrink-0" />
      ) : (
        <Hand aria-hidden className="size-3.5 shrink-0" />
      )}
      <span
        role="status"
        className="min-w-0 truncate"
        dir="auto"
        title={children === undefined ? text : typeof children === "string" ? children : undefined}
      >
        {children ?? text}
      </span>
      {action && <span className="flex shrink-0 items-center text-foreground">{action}</span>}
    </div>
  )
}

export { StageBadge }
