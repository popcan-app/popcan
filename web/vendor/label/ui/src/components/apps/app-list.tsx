import { ArrowUp } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { moveListFocus } from "../../lib/list-keys"
import { pressTarget, type PressTargetProps } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { CountBadge } from "../count-badge"
import { AppIcon } from "../launcher/app-icon"
import { Progress } from "../meter"
import { Skeleton } from "../skeleton"
import { AppStateBadge } from "./app-state-badge"
import { appStateLabels, percentOf, type AppLook, type AppState } from "./app-state"

const rowSelector = '[data-slot="app-list-item"]:not(:disabled), [data-slot="app-list-link"]:not(:disabled)'

export interface AppListProps extends ComponentProps<"nav"> {
  label: string
  header?: ReactNode
  footer?: ReactNode
}

function AppList({ label, header, footer, className, children, onKeyDown, ...props }: AppListProps) {
  return (
    <nav
      data-slot="app-list"
      aria-label={label}
      className={cn("flex h-full min-h-0 min-w-0 flex-col", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveListFocus(event, rowSelector)
      }}
      {...props}
    >
      {header && (
        <div data-slot="app-list-header" className="grid min-w-0 shrink-0 gap-2 px-3 pt-3 pb-2">
          {header}
        </div>
      )}
      <div
        data-slot="app-list-rows"
        className="grid min-h-0 min-w-0 flex-1 content-start overflow-y-auto px-1.5 pb-3 [scrollbar-width:thin]"
      >
        {children}
      </div>
      {footer && (
        <div data-slot="app-list-footer" className="min-w-0 shrink-0 border-t border-border p-1.5">
          {footer}
        </div>
      )}
    </nav>
  )
}

export type AppListGroupTone = "neutral" | "warn" | "agent"

const groupTones: Record<AppListGroupTone, string> = {
  neutral: "text-muted-foreground",
  warn: "text-warn",
  agent: "text-agent",
}

export interface AppListGroupProps extends ComponentProps<"section"> {
  label: string
  tone?: AppListGroupTone
  count?: number
}

function AppListGroup({ label, tone = "neutral", count, className, children, ...props }: AppListGroupProps) {
  const labelId = useId()
  return (
    <section
      data-slot="app-list-group"
      aria-labelledby={labelId}
      className={cn("grid min-w-0 gap-px pt-2.5", className)}
      {...props}
    >
      <h3
        id={labelId}
        className={cn("flex min-w-0 items-center gap-1.5 px-2 pb-1 text-label font-semibold", groupTones[tone])}
      >
        <span className="min-w-0 flex-1 truncate" dir="auto">
          {label}
        </span>
        {count !== undefined && <span className="shrink-0 font-normal tabular-nums">{count}</span>}
      </h3>
      {children}
    </section>
  )
}

const rowClass =
  "flex w-full min-w-0 items-center text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45 aria-[current=page]:bg-selected"

export interface UpdateMarkProps extends Omit<ComponentProps<"span">, "children"> {
  label?: string
}

function UpdateMark({ label, className, ...props }: UpdateMarkProps) {
  return (
    <span
      data-slot="update-mark"
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      title={label}
      className={cn(
        "grid size-4.5 shrink-0 place-items-center rounded-full bg-ok text-surface [&_svg]:size-3",
        className,
      )}
      {...props}
    >
      <ArrowUp aria-hidden />
    </span>
  )
}

export interface AppListItemLabels {
  states: Record<AppState, string>
  unread: (count: number) => string
  update: string
  progress: string
}

export const appListItemLabels: AppListItemLabels = {
  states: appStateLabels,
  unread: (count) => `${count} new`,
  update: "Update ready",
  progress: "Progress",
}

interface AppListItemOwnProps extends AppLook {
  state: AppState
  line?: string
  unread?: number
  update?: boolean
  progress?: number | null
  selected?: boolean
  className?: string
  labels?: Partial<AppListItemLabels>
}

export type AppListItemProps = PressTargetProps<AppListItemOwnProps>

function AppListItem({
  name,
  iconSrc,
  color,
  paint,
  state,
  line,
  unread = 0,
  update = false,
  progress,
  selected = false,
  className,
  labels: labelOverrides,
  ...rest
}: AppListItemProps) {
  const labels = { ...appListItemLabels, ...labelOverrides }
  const stateLabel = labels.states[state]
  const busy = progress !== undefined
  const percent = percentOf(progress)
  const text = state === "you" ? stateLabel : (line ?? stateLabel)
  return pressTarget({
    ...rest,
    "data-slot": "app-list-item",
    "aria-current": selected ? "page" : undefined,
    className: cn(rowClass, "min-h-13 gap-3 rounded-xl px-2 py-1.5", className),
    children: (
      <>
        <span data-state={state} className="relative flex shrink-0">
          <AppIcon
            name={name}
            src={iconSrc}
            color={color}
            paint={paint}
            size="lg"
            className={state === "off" ? "opacity-50 grayscale" : undefined}
          />
          <AppStateBadge state={state} className="absolute -end-1 -bottom-1" />
        </span>
        <span className="grid min-w-0 flex-1 gap-0.5 leading-tight">
          <span className="truncate text-sm font-medium" dir="auto" title={name}>
            {name}
          </span>
          {busy ? (
            <Progress
              value={percent}
              label={labels.progress}
              valueText={percent === null ? undefined : `${percent}%`}
              className="my-1"
            />
          ) : (
            <span
              className={cn(
                "truncate text-xs text-muted-foreground",
                state === "needs-you" && "font-medium text-warn",
                state === "you" && "text-primary",
              )}
              dir="auto"
              title={text}
            >
              {text}
            </span>
          )}
          {(busy || text !== stateLabel) && <span className="sr-only">{stateLabel}</span>}
        </span>
        {unread > 0 && <CountBadge count={unread} label={labels.unread(unread)} />}
        {update && !busy && <UpdateMark label={labels.update} />}
      </>
    ),
  })
}

interface AppListLinkOwnProps {
  label: string
  description?: string
  icon?: ReactNode
  end?: ReactNode
  tone?: "neutral" | "ok"
  selected?: boolean
  className?: string
}

export type AppListLinkProps = PressTargetProps<AppListLinkOwnProps>

function AppListLink({
  label,
  description,
  icon,
  end,
  tone = "neutral",
  selected = false,
  className,
  ...rest
}: AppListLinkProps) {
  return pressTarget({
    ...rest,
    "data-slot": "app-list-link",
    "aria-current": selected ? "page" : undefined,
    className: cn(
      rowClass,
      "min-h-9 gap-2.5 rounded-lg px-2 py-1.5 [&_svg]:size-4 [&_svg]:shrink-0",
      tone === "ok" ? "text-ok" : "text-muted-foreground",
      className,
    ),
    children: (
      <>
        {icon && (
          <span aria-hidden className="flex shrink-0">
            {icon}
          </span>
        )}
        <span className="grid min-w-0 flex-1 leading-tight">
          <span
            className={cn("truncate text-sm font-medium", description && "text-foreground")}
            dir="auto"
            title={label}
          >
            {label}
          </span>
          {description && (
            <span className="truncate text-xs text-muted-foreground" dir="auto" title={description}>
              {description}
            </span>
          )}
        </span>
        {end && <span className="flex shrink-0 items-center gap-1.5">{end}</span>}
      </>
    ),
  })
}

export interface AppListSkeletonProps extends Omit<ComponentProps<"div">, "children"> {
  rows?: number
}

function AppListSkeleton({ rows = 6, className, ...props }: AppListSkeletonProps) {
  return (
    <div data-slot="app-list-skeleton" aria-hidden className={cn("grid min-w-0 gap-px pt-2.5", className)} {...props}>
      {Array.from({ length: Math.min(50, Math.max(0, Math.floor(rows))) }, (_, row) => (
        <div key={row} className="flex min-h-13 items-center gap-3 px-2 py-1.5">
          <Skeleton className="size-10 shrink-0 rounded-xl" />
          <div className="grid flex-1 gap-1.5">
            <Skeleton className="h-3.5 w-1/2" />
            <Skeleton className="h-3 w-4/5" />
          </div>
        </div>
      ))}
    </div>
  )
}

export { AppList, AppListGroup, AppListItem, AppListLink, AppListSkeleton, UpdateMark }
