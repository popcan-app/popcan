import { useId, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../lib/utils"

const itemSelector = '[data-slot="source-list-item"]:not(:disabled):not([aria-disabled="true"])'

function moveFocus(event: KeyboardEvent<HTMLElement>) {
  const keys = ["ArrowDown", "ArrowUp", "Home", "End"]
  if (!keys.includes(event.key)) return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>(itemSelector)]
  const index = items.indexOf(document.activeElement as HTMLElement)
  if (index === -1 || items.length === 0) return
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

export interface SourceListProps extends ComponentProps<"nav"> {
  label: string
  highlightOnFocus?: boolean
}

function SourceList({ label, highlightOnFocus = false, className, onKeyDown, ...props }: SourceListProps) {
  return (
    <nav
      data-slot="source-list"
      data-highlight={highlightOnFocus || undefined}
      aria-label={label}
      className={cn("group/source-list grid min-w-0 content-start", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveFocus(event)
      }}
      {...props}
    />
  )
}

export interface SourceListGroupProps extends Omit<ComponentProps<"div">, "title"> {
  label?: ReactNode
  action?: ReactNode
}

function SourceListGroup({ label, action, className, children, ...props }: SourceListGroupProps) {
  const labelId = useId()
  return (
    <div data-slot="source-list-group" className={cn("grid min-w-0 gap-px", className)} {...props}>
      {(label || action) && (
        <div
          data-slot="source-list-group-label"
          className="flex min-w-0 items-center justify-between gap-2 px-2 pt-2.5 pb-0.75 text-label font-semibold text-muted-foreground"
        >
          {label && (
            <span id={labelId} className="min-w-0 flex-1 truncate">
              {label}
            </span>
          )}
          {action}
        </div>
      )}
      <ul aria-labelledby={label ? labelId : undefined} className="grid min-w-0 gap-px">
        {children}
      </ul>
    </div>
  )
}

export type SourceListItemSize = "sm" | "nav" | "md" | "lg"

export type SourceListIconTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

interface ItemContent {
  icon?: ReactNode
  iconTone?: SourceListIconTone
  label: string
  description?: ReactNode
  badge?: ReactNode
  count?: number
  countLabel?: string
  size?: SourceListItemSize
  selected?: boolean
}

const itemClass =
  "group/source-list-item flex w-full min-w-0 items-center text-start text-sm text-foreground outline-hidden not-disabled:hover:bg-hover aria-[current=page]:bg-selected disabled:opacity-45 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"

const sizeClasses: Record<SourceListItemSize, string> = {
  sm: "min-h-7 gap-2 rounded-md px-2",
  nav: "min-h-7.5 gap-2.5 rounded-md-plus px-2",
  md: "min-h-9 gap-2.5 rounded-lg px-2 py-1.5",
  lg: "min-h-11.5 gap-2.5 rounded-lg px-2 py-1.5",
}

const tileSizes: Record<SourceListItemSize, string> = {
  sm: "size-5 rounded-sm [&>svg]:size-3",
  nav: "size-5 rounded-sm [&>svg]:size-3",
  md: "size-6 rounded-md [&>svg]:size-3.5",
  lg: "size-7.5 rounded-lg [&>svg]:size-4",
}

const toneClasses: Record<SourceListIconTone, string> = {
  neutral: "bg-surface-2 text-muted-foreground",
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
}

const highlightClass =
  "group-data-highlight/source-list:group-focus-within/source-list:aria-[current=page]:bg-brand group-data-highlight/source-list:group-focus-within/source-list:aria-[current=page]:text-brand-foreground group-data-highlight/source-list:aria-[current=page]:focus-visible:outline-0 group-data-highlight/source-list:group-focus-within/source-list:aria-[current=page]:[&_[data-slot=count-badge]]:bg-brand-foreground/22 group-data-highlight/source-list:group-focus-within/source-list:aria-[current=page]:[&_[data-slot=count-badge]]:text-brand-foreground group-data-highlight/source-list:group-focus-within/source-list:aria-[current=page]:[&_[data-slot=source-list-description]]:text-current"

function Count({ count, label }: { count: number; label?: string }) {
  if (!Number.isFinite(count) || count < 0) return null
  const shown = Math.floor(count)
  return (
    <span
      data-slot="source-list-count"
      title={label}
      className="shrink-0 text-label text-muted-foreground tabular-nums group-aria-[current=page]/source-list-item:text-current"
    >
      {label ? (
        <>
          <span aria-hidden>{shown}</span>
          <span className="sr-only">{label}</span>
        </>
      ) : (
        shown
      )}
    </span>
  )
}

function Content({ icon, iconTone, label, description, badge, count, countLabel, size }: ItemContent) {
  const tall = size === "lg"
  return (
    <>
      {icon &&
        (iconTone ? (
          <span
            aria-hidden
            data-slot="source-list-icon"
            data-tone={iconTone}
            className={cn("grid shrink-0 place-items-center squircle", tileSizes[size ?? "sm"], toneClasses[iconTone])}
          >
            {icon}
          </span>
        ) : (
          <span
            aria-hidden
            data-slot="source-list-icon"
            className="grid min-w-4 shrink-0 place-items-center text-muted-foreground group-aria-[current=page]/source-list-item:text-current [&>svg]:size-4"
          >
            {icon}
          </span>
        ))}
      <span className={cn("grid min-w-0 flex-1", tall && "leading-[1.3]")}>
        <span
          className={cn("truncate group-aria-[current=page]/source-list-item:font-semibold", tall && "font-medium")}
          dir="auto"
          title={label}
        >
          {label}
        </span>
        {description && (
          <span data-slot="source-list-description" className="truncate text-label text-muted-foreground" dir="auto">
            {description}
          </span>
        )}
      </span>
      {count !== undefined && <Count count={count} label={countLabel} />}
      {badge && <span className="flex shrink-0 items-center gap-2">{badge}</span>}
    </>
  )
}

export type SourceListItemProps = ItemContent &
  (
    | ({ href: string } & Omit<ComponentProps<"a">, "children">)
    | ({ href?: undefined } & Omit<ComponentProps<"button">, "children">)
  )

function SourceListItem(props: SourceListItemProps) {
  const {
    icon,
    iconTone,
    label,
    description,
    badge,
    count,
    countLabel,
    size,
    selected = false,
    className,
    ...rest
  } = props
  const resolvedSize = size ?? (description ? "lg" : "sm")
  const content = (
    <Content
      icon={icon}
      iconTone={iconTone}
      label={label}
      description={description}
      badge={badge}
      count={count}
      countLabel={countLabel}
      size={resolvedSize}
    />
  )
  const shared = {
    "data-slot": "source-list-item",
    "aria-current": selected ? ("page" as const) : undefined,
    className: cn(itemClass, sizeClasses[resolvedSize], highlightClass, className),
    "data-size": resolvedSize,
  }
  return (
    <li className="min-w-0">
      {rest.href !== undefined ? (
        <a {...shared} {...rest}>
          {content}
        </a>
      ) : (
        <button type="button" {...shared} {...rest}>
          {content}
        </button>
      )}
    </li>
  )
}

export { SourceList, SourceListGroup, SourceListItem }
