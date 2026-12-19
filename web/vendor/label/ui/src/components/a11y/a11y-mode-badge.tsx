import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Pill } from "../tag"

export interface A11yModeBadgeLabels {
  on: string
  paused: (app: string) => string
}

export const a11yModeBadgeLabels: A11yModeBadgeLabels = {
  on: "Accessibility mode on",
  paused: (app) => (app ? `Accessibility mode on · off in ${app}` : "Accessibility mode on · off in this app"),
}

export interface A11yModeBadgeProps extends Omit<ComponentProps<"span">, "children"> {
  paused?: boolean
  app?: string
  action?: ReactNode
  labels?: Partial<A11yModeBadgeLabels>
}

function A11yModeBadge({ paused = false, app, action, labels, className, ...props }: A11yModeBadgeProps) {
  const l = { ...a11yModeBadgeLabels, ...labels }
  const text = paused ? l.paused(app ?? "") : l.on
  return (
    <span
      data-slot="a11y-mode-badge"
      data-paused={paused || undefined}
      className={cn("inline-flex max-w-full min-w-0 flex-wrap items-center gap-2", className)}
      {...props}
    >
      <Pill tone={paused ? "warn" : "primary"} title={text}>
        {text}
      </Pill>
      {action}
    </span>
  )
}

export { A11yModeBadge }
