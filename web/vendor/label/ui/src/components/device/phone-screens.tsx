import { useEffect, useId, useMemo, useRef, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { previewText } from "../comms/comms-format"
import { AppIcon, type AppIconProps } from "../launcher/app-icon"
import { SourceList, SourceListGroup, SourceListItem } from "../source-list"
import { StatusDot, type Status } from "../status-dot"
import { DeviceStage, type DeviceStageProps } from "./device-stage"

export type PhoneScreensMode = "auto" | "narrow" | "wide"

export type PhoneScreenState = "own" | "working" | "needs-you" | "paused" | "failed" | "done"

const stateDots: Record<PhoneScreenState, Status | null> = {
  own: null,
  working: "busy",
  "needs-you": "warn",
  paused: "off",
  failed: "error",
  done: "ok",
}

export interface PhoneScreenItem extends Pick<AppIconProps, "color" | "paint"> {
  id: string
  title: string
  app: string
  iconSrc?: string
  state: PhoneScreenState
}

export interface ScreenListLabels {
  label: string
  states: Record<PhoneScreenState, string>
}

export const screenListLabels: ScreenListLabels = {
  label: "Screens",
  states: {
    own: "Yours",
    working: "Working",
    "needs-you": "Needs you",
    paused: "Paused",
    failed: "Failed",
    done: "Done",
  },
}

export interface ScreenListProps extends Omit<ComponentProps<"nav">, "children" | "onChange"> {
  screens: readonly PhoneScreenItem[]
  value: string
  onValueChange: (id: string) => void
  mode?: PhoneScreensMode
  labels?: { label?: string; states?: Partial<Record<PhoneScreenState, string>> }
}

const rowByMode: Record<PhoneScreensMode, string> = {
  auto: "max-lg:[&>ul]:-m-1 max-lg:[&>ul]:flex max-lg:[&>ul]:overflow-x-auto max-lg:[&>ul]:p-1 max-lg:[&>ul>li]:w-56 max-lg:[&>ul>li]:max-w-[80%] max-lg:[&>ul>li]:shrink-0",
  narrow:
    "[&>ul]:-m-1 [&>ul]:flex [&>ul]:overflow-x-auto [&>ul]:p-1 [&>ul>li]:w-56 [&>ul>li]:max-w-[80%] [&>ul>li]:shrink-0",
  wide: "",
}

function moveAcross(event: KeyboardEvent<HTMLElement>) {
  if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>('[data-slot="source-list-item"]')]
  const index = items.findIndex((item) => item === item.ownerDocument.activeElement)
  if (index === -1) return
  event.preventDefault()
  const rtl = getComputedStyle(event.currentTarget).direction === "rtl"
  const next = items[index + ((event.key === "ArrowRight") !== rtl ? 1 : -1)]
  next?.focus()
}

function ScreenListItem({
  screen,
  stateText,
  selected,
  onChoose,
}: {
  screen: PhoneScreenItem
  stateText: string
  selected: boolean
  onChoose: (id: string) => void
}) {
  const dot = stateDots[screen.state]
  const { app, iconSrc, color, paint } = screen
  const icon = useMemo(
    () => <AppIcon name={app} src={iconSrc} color={color} paint={paint} />,
    [app, iconSrc, color, paint],
  )
  const badge = useMemo(() => dot && <StatusDot status={dot} label={null} />, [dot])
  const description = useMemo(
    () => (
      <span className="flex min-w-0 gap-1">
        <span className="min-w-0 truncate" dir="auto">
          {previewText(app, 120)}
        </span>
        <span className="shrink-0">· {stateText}</span>
      </span>
    ),
    [app, stateText],
  )
  return (
    <SourceListItem
      data-state={screen.state}
      icon={icon}
      label={previewText(screen.title, 200)}
      description={description}
      badge={badge}
      selected={selected}
      onClick={() => onChoose(screen.id)}
    />
  )
}

function ScreenList({
  screens,
  value,
  onValueChange,
  mode = "auto",
  labels,
  className,
  onKeyDown,
  ...props
}: ScreenListProps) {
  const states = { ...screenListLabels.states, ...labels?.states }
  const chosenIndex = screens.findIndex((screen) => screen.id === value)
  const groupRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const row = groupRef.current?.querySelector("ul")
    const chosen = row?.children[chosenIndex]
    if (!row || !chosen) return
    const box = row.getBoundingClientRect()
    const item = chosen.getBoundingClientRect()
    if (item.left < box.left) row.scrollLeft += item.left - box.left
    else if (item.right > box.right) row.scrollLeft += item.right - box.right
  }, [chosenIndex])

  return (
    <SourceList
      {...props}
      data-slot="screen-list"
      label={labels?.label ?? screenListLabels.label}
      className={className}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveAcross(event)
      }}
    >
      <SourceListGroup ref={groupRef} className={rowByMode[mode]}>
        {screens.map((screen) => (
          <ScreenListItem
            key={screen.id}
            screen={screen}
            stateText={states[screen.state]}
            selected={screen.id === value}
            onChoose={onValueChange}
          />
        ))}
      </SourceListGroup>
    </SourceList>
  )
}

export interface ScreenRequestProps extends Omit<ComponentProps<"div">, "title" | "children"> {
  title: string
  description?: string
  actions: ReactNode
}

function ScreenRequest({ title, description, actions, className, ...props }: ScreenRequestProps) {
  const titleId = useId()
  return (
    <div
      data-slot="screen-request"
      role="group"
      aria-labelledby={titleId}
      className={cn("flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 border-y border-border py-3", className)}
      {...props}
    >
      <div className="grid min-w-0 flex-1 basis-40 gap-0.5">
        <p id={titleId} className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
          {previewText(title, 300)}
        </p>
        {description && (
          <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {previewText(description, 600)}
          </p>
        )}
      </div>
      <div className="flex max-w-full min-w-0 flex-wrap items-center gap-1.5">{actions}</div>
    </div>
  )
}

export interface ScreenPreviewLabels {
  openTask: string
  screen: (title: string) => string
}

export const screenPreviewLabels: ScreenPreviewLabels = {
  openTask: "Open task",
  screen: (title) => `${title}, phone screen`,
}

export interface ScreenPreviewProps
  extends
    Omit<ComponentProps<"div">, "title">,
    Pick<DeviceStageProps, "aspectRatio" | "orientation" | "outline" | "badge" | "overlay" | "controls"> {
  title: string
  headingAs?: "h2" | "h3"
  onOpenTask?: () => void
  taskHref?: string
  request?: ReactNode
  labels?: Partial<ScreenPreviewLabels>
}

function ScreenPreview({
  title: rawTitle,
  headingAs: Heading = "h3",
  onOpenTask,
  taskHref,
  request,
  aspectRatio,
  orientation,
  outline,
  badge,
  overlay,
  controls,
  labels: labelOverrides,
  className,
  children,
  ...props
}: ScreenPreviewProps) {
  const labels = { ...screenPreviewLabels, ...labelOverrides }
  const title = previewText(rawTitle, 200)
  const hasAction = taskHref !== undefined || onOpenTask !== undefined
  return (
    <div data-slot="screen-preview" className={cn("grid min-w-0 content-start gap-3", className)} {...props}>
      <div
        className={cn("flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1.5", hasAction && "min-h-8")}
      >
        <Heading className="min-w-0 flex-1 basis-32 truncate text-sm font-medium" dir="auto" title={title}>
          {title}
        </Heading>
        {taskHref !== undefined ? (
          <Button asChild variant="ghost" className="bg-hover">
            <a href={taskHref} onClick={onOpenTask}>
              {labels.openTask}
            </a>
          </Button>
        ) : (
          onOpenTask && (
            <Button variant="ghost" className="bg-hover" onClick={onOpenTask}>
              {labels.openTask}
            </Button>
          )
        )}
      </div>
      <div data-slot="screen-preview-request" aria-live="polite" className="min-w-0 empty:-mt-3">
        {request}
      </div>
      <DeviceStage
        look="quiet"
        label={labels.screen(title)}
        aspectRatio={aspectRatio}
        orientation={orientation}
        outline={outline}
        badge={badge}
        overlay={overlay}
        controls={controls}
        className="h-120"
      >
        {children}
      </DeviceStage>
    </div>
  )
}

export interface PhoneScreensProps extends ComponentProps<"div"> {
  list: ReactNode
  preview: ReactNode
  mode?: PhoneScreensMode
}

const gridByMode: Record<PhoneScreensMode, string> = {
  auto: "lg:grid-cols-[minmax(0,1fr)_minmax(0,22.5rem)] lg:grid-rows-[auto_1fr]",
  narrow: "",
  wide: "grid-cols-[minmax(0,1fr)_minmax(0,22.5rem)] grid-rows-[auto_1fr]",
}

const previewByMode: Record<PhoneScreensMode, string> = {
  auto: "lg:col-start-2 lg:row-span-2 lg:row-start-1",
  narrow: "",
  wide: "col-start-2 row-span-2 row-start-1",
}

function PhoneScreens({ list, preview, mode = "auto", className, children, ...props }: PhoneScreensProps) {
  return (
    <div
      data-slot="phone-screens"
      data-mode={mode}
      className={cn("grid min-w-0 grid-cols-1 gap-x-14 gap-y-6", gridByMode[mode], className)}
      {...props}
    >
      <div data-slot="phone-screens-list" className="min-w-0">
        {list}
      </div>
      <div data-slot="phone-screens-preview" className={cn("min-w-0", previewByMode[mode])}>
        {preview}
      </div>
      {children && <div className="min-w-0">{children}</div>}
    </div>
  )
}

export { PhoneScreens, ScreenList, ScreenPreview, ScreenRequest }
