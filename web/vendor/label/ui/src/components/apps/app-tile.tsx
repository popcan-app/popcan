import { Plus } from "lucide-react"
import type { ComponentProps } from "react"
import { pressTarget, type PressTargetProps } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { CountBadge } from "../count-badge"
import { AppIcon } from "../launcher/app-icon"
import { Skeleton } from "../skeleton"
import { UpdateMark } from "./app-list"
import { AppStateBadge } from "./app-state-badge"
import { appStateLabels, percentOf, type AppLook, type AppState } from "./app-state"

export type AppTileGridProps = ComponentProps<"ul">

function AppTileGrid({ className, ...props }: AppTileGridProps) {
  return (
    <ul
      data-slot="app-tile-grid"
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(9rem,100%),1fr))] gap-2", className)}
      {...props}
    />
  )
}

const tileClass =
  "grid w-full min-w-0 justify-items-center gap-0.5 rounded-2xl px-3 py-4 text-center outline-none not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45"

export interface AppTileLabels {
  states: Record<AppState, string>
  unread: (count: number) => string
  update: string
  updating: string
  percent: (percent: number) => string
}

export const appTileLabels: AppTileLabels = {
  states: appStateLabels,
  unread: (count) => `${count} new`,
  update: "Update ready",
  updating: "Updating",
  percent: (percent) => `${percent}%`,
}

interface AppTileOwnProps extends AppLook {
  state: AppState
  line?: string
  unread?: number
  update?: boolean
  progress?: number | null
  className?: string
  labels?: Partial<AppTileLabels>
}

export type AppTileProps = PressTargetProps<AppTileOwnProps>

function AppTile({
  name,
  iconSrc,
  color,
  paint,
  state,
  line,
  unread = 0,
  update = false,
  progress,
  className,
  labels: labelOverrides,
  ...rest
}: AppTileProps) {
  const labels = { ...appTileLabels, ...labelOverrides }
  const percent = percentOf(progress)
  const stateLabel = labels.states[state]
  const own = state === "you" ? stateLabel : (line ?? stateLabel)
  const busy = progress !== undefined
  const work = state === "installing" ? stateLabel : labels.updating
  const text = !busy ? own : percent === null ? work : `${work}, ${labels.percent(percent)}`
  const statesItself = text === stateLabel || (busy && state === "installing")
  return (
    <li className="min-w-0">
      {pressTarget({
        ...rest,
        "data-slot": "app-tile",
        className: cn(tileClass, className),
        children: (
          <>
            <span data-state={state} className="relative mb-2 flex">
              <AppIcon
                name={name}
                src={iconSrc}
                color={color}
                paint={paint}
                size="xl"
                className={state === "off" ? "opacity-50 grayscale" : undefined}
              />
              {unread > 0 && (
                <CountBadge
                  count={unread}
                  label={labels.unread(unread)}
                  className="absolute -end-2 -top-1.5 ring-2 ring-surface"
                />
              )}
              {update && !busy ? (
                <UpdateMark label={labels.update} className="absolute -end-1.5 -bottom-1 ring-2 ring-surface" />
              ) : (
                <AppStateBadge state={state} className="absolute -end-1.5 -bottom-1 ring-surface" />
              )}
            </span>
            <span className="max-w-full truncate text-sm font-medium" dir="auto" title={name}>
              {name}
            </span>
            <span
              className="line-clamp-2 max-w-full text-xs text-muted-foreground tabular-nums [overflow-wrap:anywhere]"
              dir="auto"
            >
              {text}
            </span>
            {!statesItself && <span className="sr-only">{stateLabel}</span>}
          </>
        ),
      })}
    </li>
  )
}

export interface AddAppTileLabels {
  label: string
  description: string
}

export const addAppTileLabels: AddAppTileLabels = {
  label: "Install an app",
  description: "Google Play, F-Droid or a file",
}

interface AddAppTileOwnProps {
  className?: string
  labels?: Partial<AddAppTileLabels>
}

export type AddAppTileProps = PressTargetProps<AddAppTileOwnProps>

function AddAppTile({ className, labels: labelOverrides, ...rest }: AddAppTileProps) {
  const labels = { ...addAppTileLabels, ...labelOverrides }
  return (
    <li className="min-w-0">
      {pressTarget({
        ...rest,
        "data-slot": "add-app-tile",
        className: cn(tileClass, className),
        children: (
          <>
            <span
              aria-hidden
              className="squircle-strong mb-2 grid size-16 place-items-center rounded-3xl bg-muted text-muted-foreground [&_svg]:size-6"
            >
              <Plus />
            </span>
            <span className="max-w-full truncate text-sm font-medium">{labels.label}</span>
            <span className="max-w-full text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {labels.description}
            </span>
          </>
        ),
      })}
    </li>
  )
}

function AppTileSkeleton({ className, ...props }: Omit<ComponentProps<"li">, "children">) {
  return (
    <li
      data-slot="app-tile-skeleton"
      aria-hidden
      className={cn("grid min-w-0 justify-items-center gap-2 px-3 py-4", className)}
      {...props}
    >
      <Skeleton className="size-16 rounded-3xl" />
      <Skeleton className="w-2/3" />
    </li>
  )
}

export { AddAppTile, AppTile, AppTileGrid, AppTileSkeleton }
