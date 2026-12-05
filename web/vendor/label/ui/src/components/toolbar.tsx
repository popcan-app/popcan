import { Search } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { Kbd } from "./kbd"

export interface ToolbarProps extends Omit<ComponentProps<"header">, "title"> {
  title: ReactNode
  subtitle?: ReactNode
  leading?: ReactNode
  tabs?: ReactNode
  actions?: ReactNode
}

function Toolbar({ title, subtitle, leading, tabs, actions, className, ...props }: ToolbarProps) {
  return (
    <header
      data-slot="toolbar"
      className={cn(
        "flex min-h-12 min-w-0 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-border ps-3.5 pe-2.5 py-1.5",
        className,
      )}
      {...props}
    >
      {leading && <div className="flex shrink-0 items-center gap-1">{leading}</div>}
      <div data-slot="toolbar-title" className="me-1.5 grid max-w-full min-w-0 shrink leading-tight">
        <h1 className="truncate text-sm font-semibold" dir="auto" title={typeof title === "string" ? title : undefined}>
          {title}
        </h1>
        {subtitle && (
          <p
            className="truncate text-label text-muted-foreground"
            dir="auto"
            title={typeof subtitle === "string" ? subtitle : undefined}
          >
            {subtitle}
          </p>
        )}
      </div>
      <div className="flex min-w-0 flex-1 items-center gap-2">{tabs}</div>
      {actions && (
        <div data-slot="toolbar-actions" className="flex max-w-full min-w-0 flex-wrap items-center gap-1">
          {actions}
        </div>
      )}
    </header>
  )
}

export interface SearchTriggerLabels {
  label: string
}

export const searchTriggerLabels: SearchTriggerLabels = {
  label: "Search",
}

export interface SearchTriggerProps extends Omit<ComponentProps<"button">, "children"> {
  label?: string
  shortcut?: string
}

function SearchTrigger({ label = searchTriggerLabels.label, shortcut, className, ...props }: SearchTriggerProps) {
  return (
    <button
      type="button"
      data-slot="search-trigger"
      aria-keyshortcuts={shortcut}
      className={cn(
        "inline-flex min-h-7 w-50 max-w-full min-w-0 items-center gap-1.5 rounded-md bg-surface-2 ps-2 pe-1.5 text-sm text-muted-foreground not-disabled:hover:text-foreground disabled:opacity-45 [&>svg]:size-4 [&>svg]:shrink-0",
        className,
      )}
      {...props}
    >
      <Search aria-hidden />
      <span className="min-w-0 flex-1 truncate text-start">{label}</span>
      {shortcut && <Kbd aria-hidden>{shortcut}</Kbd>}
    </button>
  )
}

export { SearchTrigger, Toolbar }
