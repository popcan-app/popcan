import { BellOff, Bot, Ellipsis } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import { AppIcon, type AppIconProps } from "../launcher/app-icon"
import { Tag } from "../tag"
import { displayText, needsClamp } from "./inbox-format"

export type NotificationSource = "app" | "agent"

export type NotificationLevel = "info" | "attention" | "urgent"

export interface NotificationAction {
  id: string
  label: string
  tone?: "default" | "danger"
  disabled?: boolean
  onSelect: () => void
}

const noActions: readonly NotificationAction[] = []

export interface NotificationRowLabels {
  unreadLabel: string
  muteLabel: string
  menuLabel: string
  expandLabel: string
  collapseLabel: string
}

export const notificationRowLabels: NotificationRowLabels = {
  unreadLabel: "Unread",
  muteLabel: "Mute this sender",
  menuLabel: "More actions",
  expandLabel: "Show more",
  collapseLabel: "Show less",
}

export interface NotificationRowProps extends Omit<ComponentProps<"article">, "title" | "onSelect"> {
  title: string
  body?: string
  time?: string
  dateTime?: string
  source?: NotificationSource
  sender: string
  device?: string
  app?: string
  appColor?: AppIconProps["color"]
  appSrc?: string
  icon?: ReactNode
  level?: NotificationLevel
  levelLabel?: string
  unread?: boolean
  unreadLabel?: string
  selected?: boolean
  onSelect?: () => void
  actions?: readonly NotificationAction[]
  maxActions?: number
  onMute?: () => void
  muteLabel?: string
  menuLabel?: string
  expanded?: boolean
  defaultExpanded?: boolean
  onExpandedChange?: (expanded: boolean) => void
  expandLabel?: string
  collapseLabel?: string
  clampChars?: number
}

function NotificationRow({
  title,
  body,
  time,
  dateTime,
  source = "app",
  sender,
  device,
  app,
  appColor,
  appSrc,
  icon,
  level,
  levelLabel,
  unread = false,
  unreadLabel = notificationRowLabels.unreadLabel,
  selected = false,
  onSelect,
  actions = noActions,
  maxActions = 8,
  onMute,
  muteLabel = notificationRowLabels.muteLabel,
  menuLabel = notificationRowLabels.menuLabel,
  expanded,
  defaultExpanded = false,
  onExpandedChange,
  expandLabel = notificationRowLabels.expandLabel,
  collapseLabel = notificationRowLabels.collapseLabel,
  clampChars = 180,
  className,
  ...props
}: NotificationRowProps) {
  const bodyId = useId()
  const [isExpanded, setExpanded] = useControllable(expanded, defaultExpanded, onExpandedChange)
  const safeTitle = displayText(title, 300).text
  const safeBody = body === undefined ? "" : displayText(body).text
  const safeSender = [sender, device ?? ""]
    .map((part) => displayText(part, 120).text)
    .filter((part) => part !== "")
    .join(" · ")
  const clampable = safeBody !== "" && needsClamp(safeBody, clampChars)
  const shownActions = actions.slice(0, Math.max(0, Math.floor(maxActions)))
  const hasMenu = shownActions.length > 0 || Boolean(onMute)

  return (
    <article
      data-slot="notification-row"
      data-state={selected ? "selected" : undefined}
      data-unread={unread || undefined}
      data-source={source}
      className={cn(
        "group/row relative flex min-w-0 items-start gap-2.5 rounded-lg-plus p-2 text-foreground",
        "hover:bg-hover data-[state=selected]:bg-selected",
        className,
      )}
      {...props}
    >
      {app ? (
        <AppIcon
          data-slot="notification-row-icon"
          name={app}
          color={appColor}
          src={appSrc}
          size="md"
          className="mt-0.5"
        />
      ) : (
        <span
          data-slot="notification-row-icon"
          aria-hidden
          className={cn(
            "squircle mt-0.5 grid size-7 shrink-0 place-items-center overflow-hidden rounded-md-plus [&_svg]:size-4",
            source === "agent" ? "bg-agent text-agent-foreground" : "bg-muted text-muted-foreground",
          )}
        >
          {icon ?? (source === "agent" ? <Bot /> : null)}
        </span>
      )}
      <div data-slot="notification-row-content" className="grid min-w-0 flex-1 gap-0.5">
        <div data-slot="notification-row-header" className="flex min-w-0 items-baseline gap-2">
          {unread && (
            <span data-slot="notification-row-unread" className="-me-0.5 flex shrink-0 items-center self-center">
              <span aria-hidden className="size-1.75 rounded-full bg-primary" />
              <span className="sr-only">{unreadLabel}</span>
            </span>
          )}
          <button
            type="button"
            data-slot="notification-row-open"
            aria-current={selected || undefined}
            aria-describedby={safeBody ? bodyId : undefined}
            onClick={onSelect}
            title={safeTitle}
            className={cn(
              "min-w-0 flex-1 truncate rounded-xs text-start text-sm font-semibold outline-hidden after:absolute after:inset-0 after:rounded-lg-plus focus-visible:after:outline-2 focus-visible:after:outline-ring",
            )}
            dir="auto"
          >
            {safeTitle}
          </button>
          {time && (
            <time
              data-slot="notification-row-time"
              dateTime={dateTime}
              className="shrink-0 text-2xs text-muted-foreground tabular-nums"
            >
              {time}
            </time>
          )}
        </div>
        {safeBody && (
          <p
            id={bodyId}
            data-slot="notification-row-body"
            data-clamped={clampable && !isExpanded ? true : undefined}
            className={cn(
              "min-w-0 text-xs whitespace-pre-line text-foreground/80 [overflow-wrap:anywhere]",
              clampable && !isExpanded && "line-clamp-2",
            )}
            dir="auto"
          >
            {safeBody}
          </p>
        )}
        <div
          data-slot="notification-row-meta"
          className="flex min-w-0 flex-wrap items-center gap-1 pt-0.5 text-2xs text-muted-foreground"
        >
          <span data-slot="notification-row-sender" className="min-w-0 truncate" title={safeSender} dir="auto">
            {safeSender}
          </span>
          {level && levelLabel && (
            <Tag
              data-slot="notification-row-level"
              data-level={level}
              size="sm"
              tone={source === "agent" ? "agent" : "primary"}
            >
              {levelLabel}
            </Tag>
          )}
          {clampable && (
            <button
              type="button"
              data-slot="notification-row-expand"
              aria-expanded={isExpanded}
              aria-controls={bodyId}
              onClick={() => setExpanded(!isExpanded)}
              className="relative z-10 min-h-6 min-w-0 truncate rounded-xs px-1 text-2xs font-medium text-primary outline-hidden not-disabled:hover:underline focus-visible:outline-2 focus-visible:outline-ring"
            >
              {isExpanded ? collapseLabel : expandLabel}
            </button>
          )}
        </div>
      </div>
      {hasMenu && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <IconButton data-slot="notification-row-menu" label={menuLabel} size="sm" className="relative z-10">
              <Ellipsis aria-hidden />
            </IconButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {shownActions.map((action) => (
              <DropdownMenuItem
                key={action.id}
                tone={action.tone}
                disabled={action.disabled}
                onSelect={action.onSelect}
              >
                {action.label}
              </DropdownMenuItem>
            ))}
            {shownActions.length > 0 && onMute && <DropdownMenuSeparator />}
            {onMute && (
              <DropdownMenuItem onSelect={onMute}>
                <BellOff aria-hidden />
                <span className="min-w-0 flex-1 truncate">{muteLabel}</span>
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </article>
  )
}

export { NotificationRow }
