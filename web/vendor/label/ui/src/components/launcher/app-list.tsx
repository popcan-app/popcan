import { useId, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { StatusDot } from "../status-dot"
import { AppIcon } from "./app-icon"
import type { AppColor } from "./tint"

const itemSelector = '[data-slot="app-list-item"]:not(:disabled)'

function moveFocus(event: KeyboardEvent<HTMLElement>) {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>(itemSelector)]
  const index = items.findIndex((item) => item === document.activeElement)
  if (index === -1) return
  event.preventDefault()
  const last = items.length - 1
  const next =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? last
        : event.key === "ArrowDown"
          ? Math.min(last, index + 1)
          : Math.max(0, index - 1)
  items[next]?.focus()
}

export interface AppListProps extends ComponentProps<"div"> {
  label: string
}

function AppList({ label, className, onKeyDown, ...props }: AppListProps) {
  return (
    <div
      data-slot="app-list"
      role="listbox"
      aria-label={label}
      className={cn("grid min-w-0 gap-px p-1.5", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveFocus(event)
      }}
      {...props}
    />
  )
}

export interface AppListGroupProps extends Omit<ComponentProps<"div">, "title"> {
  label: string
  icon?: ReactNode
  count?: ReactNode
}

function AppListGroup({ label, icon, count, className, children, ...props }: AppListGroupProps) {
  const labelId = useId()
  return (
    <div
      data-slot="app-list-group"
      role="group"
      aria-labelledby={labelId}
      className={cn("mt-2.5 grid min-w-0 gap-px first:mt-0", className)}
      {...props}
    >
      <div className="mx-1.5 mt-0.5 mb-1 flex min-w-0 items-center gap-1.5 text-2xs font-semibold text-muted-foreground [&_svg]:size-3.5 [&_svg]:shrink-0">
        {icon && (
          <span aria-hidden className="flex shrink-0">
            {icon}
          </span>
        )}
        <span id={labelId} className="min-w-0 flex-1 truncate" dir="auto" title={label}>
          {label}
        </span>
        {count !== undefined && <span className="shrink-0 font-normal tabular-nums">{count}</span>}
      </div>
      {children}
    </div>
  )
}

export interface AppListItemProps extends Omit<ComponentProps<"button">, "children" | "color"> {
  name: string
  packageName?: string
  color?: AppColor
  iconSrc?: string
  icon?: ReactNode
  selected?: boolean
  badges?: ReactNode
  running?: boolean
  runningLabel?: string
  size?: string
}

export interface AppListItemLabels {
  runningLabel: string
}

export const appListItemLabels: AppListItemLabels = {
  runningLabel: "Running",
}

function AppListItem({
  name,
  packageName,
  color,
  iconSrc,
  icon,
  selected = false,
  badges,
  running = false,
  runningLabel = appListItemLabels.runningLabel,
  size,
  className,
  ...props
}: AppListItemProps) {
  return (
    <button
      type="button"
      data-slot="app-list-item"
      role="option"
      aria-selected={selected}
      className={cn(
        "flex min-h-11.5 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-start text-sm outline-none not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45 aria-selected:bg-selected",
        className,
      )}
      {...props}
    >
      {icon ?? <AppIcon name={name} src={iconSrc} color={color} />}
      <span className="grid min-w-0 flex-1 leading-tight">
        <span className="truncate font-medium" dir="auto" title={name}>
          {name}
        </span>
        {packageName && (
          <span className="truncate font-mono text-2xs text-muted-foreground" title={packageName}>
            {packageName}
          </span>
        )}
      </span>
      {(badges || running || size) && (
        <span data-slot="app-list-item-meta" className="flex shrink-0 items-center gap-1.5 text-2xs">
          {badges}
          {running && <StatusDot status="ok" label={runningLabel} />}
          {size && <span className="text-muted-foreground tabular-nums">{size}</span>}
        </span>
      )}
    </button>
  )
}

export { AppList, AppListGroup, AppListItem }
