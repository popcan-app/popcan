import { ArrowRight } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { pressTarget, type PressTargetProps } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { AppIcon } from "../launcher/app-icon"
import { Skeleton } from "../skeleton"
import { appStateLabels, appSurface, type AppLook, type AppState } from "./app-state"

export type AppBoardProps = ComponentProps<"ul">

function AppBoard({ className, ...props }: AppBoardProps) {
  return (
    <ul
      data-slot="app-board"
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(13rem,100%),1fr))] gap-3.5", className)}
      {...props}
    />
  )
}

export interface AppCardLabels {
  states: Record<AppState, string>
  actions: Record<AppState, string>
}

export const appCardLabels: AppCardLabels = {
  states: appStateLabels,
  actions: {
    "needs-you": "Answer",
    you: "Go back to it",
    agent: "Watch",
    next: "See the plan",
    installing: "See progress",
    ready: "Open",
    off: "See the app",
  },
}

interface AppCardOwnProps extends AppLook {
  state: AppState
  line?: string
  screen?: ReactNode
  action?: string
  className?: string
  labels?: Partial<AppCardLabels>
}

export type AppCardProps = PressTargetProps<AppCardOwnProps>

function AppCard({
  name,
  iconSrc,
  color,
  paint,
  state,
  line,
  screen,
  action,
  className,
  labels: labelOverrides,
  ...rest
}: AppCardProps) {
  const labels = { ...appCardLabels, ...labelOverrides }
  const surface = appSurface({ name, color, paint })
  const stateLabel = labels.states[state]
  const text = state === "you" ? stateLabel : (line ?? stateLabel)
  return (
    <li className="min-w-0">
      {pressTarget({
        ...rest,
        "data-slot": "app-card",
        style: { ...rest.style, ...surface.style },
        className: cn(
          "squircle-strong group/app-card relative isolate flex h-92 w-full min-w-0 flex-col overflow-hidden rounded-widget text-start outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-45",
          surface.className,
          className,
        ),
        children: (
          <>
            <span className="grid min-w-0 gap-2 px-4.5 pt-4.5 pb-4">
              <span className="flex min-w-0 items-center gap-2 text-sm font-medium">
                <AppIcon name={name} src={iconSrc} color={color} paint={paint} size="sm" />
                <span className="min-w-0 truncate" dir="auto" title={name}>
                  {name}
                </span>
              </span>
              <span
                data-slot="app-card-line"
                className="line-clamp-2 min-h-[2.4em] min-w-0 text-lg leading-[1.2] font-semibold tracking-tight text-balance [overflow-wrap:anywhere]"
                dir="auto"
                title={text}
              >
                {text}
              </span>
              {text !== stateLabel && <span className="sr-only">{stateLabel}</span>}
            </span>
            <span
              data-slot="app-card-screen"
              aria-hidden
              inert
              className={cn(
                "relative mx-auto block w-[86%] max-w-48 flex-1 overflow-hidden rounded-t-3xl bg-(--app-panel) ring-6 ring-(--app-panel) [&>img]:w-full [&>video]:w-full",
                (state === "next" || state === "off") && "opacity-60",
              )}
            >
              {screen}
            </span>
            <span
              data-slot="app-card-action"
              className="relative z-10 flex min-w-0 items-center justify-between gap-2 bg-(--app-panel) px-4.5 py-3.5 text-sm font-semibold [&_svg]:size-4 [&_svg]:shrink-0"
            >
              <span className="min-w-0 truncate">{action ?? labels.actions[state]}</span>
              <ArrowRight aria-hidden className="rtl:-scale-x-100" />
            </span>
          </>
        ),
      })}
    </li>
  )
}

function AppCardSkeleton({ className, ...props }: Omit<ComponentProps<"li">, "children">) {
  return (
    <li data-slot="app-card-skeleton" aria-hidden className={cn("min-w-0", className)} {...props}>
      <Skeleton className="h-92 rounded-widget" />
    </li>
  )
}

export { AppBoard, AppCard, AppCardSkeleton }
