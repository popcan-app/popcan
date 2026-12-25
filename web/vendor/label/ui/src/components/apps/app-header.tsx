import { ArrowLeft, ArrowUp } from "lucide-react"
import { Fragment, type ComponentProps, type ReactNode } from "react"
import { pressTarget } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { Indicator, IndicatorGroup } from "../../motion/indicator"
import { AppIcon } from "../launcher/app-icon"
import { AppStateText } from "./app-state-badge"
import { appStateLabels, type AppLook, type AppState } from "./app-state"

export interface AppTab {
  id: string
  label: string
  href?: string
  badge?: ReactNode
}

export interface AppTabsProps extends Omit<ComponentProps<"nav">, "children"> {
  label: string
  tabs: readonly AppTab[]
  value: string
  onValueChange?: (id: string) => void
}

function AppTabs({ label, tabs, value, onValueChange, className, ...props }: AppTabsProps) {
  return (
    <nav
      data-slot="app-tabs"
      aria-label={label}
      className={cn("flex min-w-0 overflow-x-auto rounded-lg bg-hover p-0.5 [scrollbar-width:none]", className)}
      {...props}
    >
      <IndicatorGroup>
        {tabs.map((tab) => {
          const current = tab.id === value
          return (
            <Fragment key={tab.id}>
              {pressTarget({
                href: tab.href,
                onClick: onValueChange ? () => onValueChange(tab.id) : undefined,
                "data-slot": "app-tab",
                "aria-current": current ? "page" : undefined,
                className:
                  "relative isolate inline-flex min-h-7 min-w-0 flex-auto shrink-0 items-center justify-center gap-1.5 rounded-md px-3 text-sm font-medium whitespace-nowrap text-muted-foreground outline-hidden hover:text-foreground focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring aria-[current=page]:text-foreground",
                children: (
                  <>
                    <Indicator active={current} className="bg-indicator shadow-indicator" />
                    {tab.label}
                    {tab.badge}
                  </>
                ),
              })}
            </Fragment>
          )
        })}
      </IndicatorGroup>
    </nav>
  )
}

export interface AppHeaderLabels {
  back: string
  states?: Partial<Record<AppState, string>>
}

export const appHeaderLabels: AppHeaderLabels = {
  back: "All apps",
  states: appStateLabels,
}

export interface AppHeaderBack {
  href?: string
  onClick?: () => void
  always?: boolean
}

export interface AppHeaderProps extends Omit<ComponentProps<"header">, "title" | "children"> {
  title: string
  subtitle?: ReactNode
  app?: Omit<AppLook, "name">
  state?: AppState
  back?: AppHeaderBack
  update?: ReactNode
  actions?: ReactNode
  tabs?: ReactNode
  labels?: Partial<AppHeaderLabels>
}

function AppHeader({
  title,
  subtitle,
  app,
  state,
  back,
  update,
  actions,
  tabs,
  labels: labelOverrides,
  className,
  ...props
}: AppHeaderProps) {
  const labels = { ...appHeaderLabels, ...labelOverrides }
  return (
    <header
      data-slot="app-header"
      className={cn(
        "sticky top-0 z-20 flex min-h-15 min-w-0 shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b border-border bg-surface px-5 py-2.5 @max-3xl/phone-layout:px-3.5",
        className,
      )}
      {...props}
    >
      {back &&
        pressTarget({
          href: back.href,
          onClick: back.onClick,
          title: labels.back,
          "aria-label": labels.back,
          "data-slot": "app-header-back",
          className: cn(
            "-ms-1.5 grid size-9 shrink-0 place-items-center rounded-lg text-muted-foreground outline-hidden hover:bg-hover hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring [&_svg]:size-5",
            !back.always && "@3xl/phone-layout:hidden",
          ),
          children: <ArrowLeft aria-hidden className="rtl:-scale-x-100" />,
        })}
      {app && <AppIcon name={title} src={app.iconSrc} color={app.color} paint={app.paint} size="lg" />}
      <div data-slot="app-header-title" className="grid min-w-0 flex-1 basis-32 leading-tight">
        <h1 className="truncate text-md font-semibold tracking-tight" dir="auto" title={title}>
          {title}
        </h1>
        <div aria-live="polite" className="flex min-w-0 text-sm text-muted-foreground empty:hidden">
          {state ? <AppStateText state={state} labels={labels.states} /> : null}
          {subtitle && <span className="min-w-0 truncate">{subtitle}</span>}
        </div>
      </div>
      {update && (
        <div data-slot="app-header-update" className="flex max-w-full min-w-0">
          {update}
        </div>
      )}
      {tabs && (
        <div
          data-slot="app-header-tabs"
          className="flex max-w-full min-w-0 @max-3xl/phone-layout:order-last @max-3xl/phone-layout:basis-full @max-3xl/phone-layout:*:w-full"
        >
          {tabs}
        </div>
      )}
      {actions && (
        <div data-slot="app-header-actions" className="flex max-w-full min-w-0 items-center gap-1.5">
          {actions}
        </div>
      )}
    </header>
  )
}

export interface AppUpdateLinkProps {
  label: string
  href?: string
  onClick?: () => void
  className?: string
}

function AppUpdateLink({ label, href, onClick, className }: AppUpdateLinkProps) {
  return pressTarget({
    href,
    onClick,
    "data-slot": "app-update-link",
    className: cn(
      "inline-flex min-h-7.5 max-w-full min-w-0 items-center gap-1.5 rounded-full bg-ok ps-2 pe-3 text-sm font-semibold text-surface outline-hidden hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring [&_svg]:size-3.5 [&_svg]:shrink-0",
      className,
    ),
    children: (
      <>
        <ArrowUp aria-hidden />
        <span className="min-w-0 truncate tabular-nums">{label}</span>
      </>
    ),
  })
}

export { AppHeader, AppTabs, AppUpdateLink }
