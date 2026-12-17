import { Bot, Clock, Hand, Moon } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { appStateLabels, type AppState } from "./app-state"

const glyphs: Partial<Record<AppState, ReactNode>> = {
  "needs-you": "!",
  you: <Hand />,
  agent: <Bot />,
  next: <Clock />,
  off: <Moon />,
}

const badgeTones: Partial<Record<AppState, string>> = {
  "needs-you": "bg-warn text-surface",
  you: "bg-primary text-primary-foreground",
  agent: "bg-agent text-agent-foreground",
  next: "bg-muted-foreground text-surface",
  off: "bg-muted text-muted-foreground",
}

export interface AppStateBadgeProps extends Omit<ComponentProps<"span">, "children"> {
  state: AppState
}

function AppStateBadge({ state, className, ...props }: AppStateBadgeProps) {
  const glyph = glyphs[state]
  if (!glyph) return null
  return (
    <span
      data-slot="app-state-badge"
      data-state={state}
      aria-hidden
      className={cn(
        "grid size-4.5 shrink-0 place-items-center rounded-full text-2xs leading-none font-bold ring-2 ring-background [&_svg]:size-3",
        badgeTones[state],
        className,
      )}
      {...props}
    >
      {glyph}
    </span>
  )
}

const textTones: Partial<Record<AppState, string>> = {
  "needs-you": "text-warn",
  you: "text-primary",
  agent: "text-agent",
}

export interface AppStateTextProps extends Omit<ComponentProps<"span">, "children"> {
  state: AppState
  labels?: Partial<Record<AppState, string>>
}

function AppStateText({ state, labels, className, ...props }: AppStateTextProps) {
  return (
    <span
      data-slot="app-state-text"
      data-state={state}
      className={cn("min-w-0 truncate text-sm font-medium", textTones[state] ?? "text-muted-foreground", className)}
      {...props}
    >
      {labels?.[state] ?? appStateLabels[state]}
    </span>
  )
}

export { AppStateBadge, AppStateText }
