import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export interface StatusBarLabels {
  label: string
}

export const statusBarLabels: StatusBarLabels = {
  label: "Status",
}

export interface StatusBarProps extends ComponentProps<"footer"> {
  label?: string
}

function StatusBar({ label = statusBarLabels.label, className, ...props }: StatusBarProps) {
  return (
    <footer
      data-slot="status-bar"
      aria-label={label}
      className={cn(
        "flex min-h-6.5 min-w-0 shrink-0 items-center gap-4 overflow-hidden border-t border-border bg-sidebar px-3 text-label whitespace-nowrap text-muted-foreground tabular-nums",
        className,
      )}
      {...props}
    />
  )
}

export interface StatusBarItemProps extends ComponentProps<"span"> {
  icon?: ReactNode
}

function StatusBarItem({ icon, className, children, ...props }: StatusBarItemProps) {
  return (
    <span
      data-slot="status-bar-item"
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5 whitespace-nowrap [&_svg]:size-3 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 truncate">{children}</span>
    </span>
  )
}

function StatusBarSpacer() {
  return <span data-slot="status-bar-spacer" aria-hidden className="flex-1" />
}

export { StatusBar, StatusBarItem, StatusBarSpacer }
