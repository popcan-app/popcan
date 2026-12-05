import { BellOff, Check } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"

export interface NotificationDetailHeaderProps extends Omit<ComponentProps<"header">, "title"> {
  title: string
  meta?: ReactNode
  icon?: ReactNode
  as?: "h1" | "h2" | "h3"
  onMute?: () => void
  onDone?: () => void
  muteLabel?: string
  doneLabel?: string
  actions?: ReactNode
}

export interface NotificationDetailHeaderLabels {
  muteLabel: string
  doneLabel: string
}

export const notificationDetailHeaderLabels: NotificationDetailHeaderLabels = {
  muteLabel: "Mute this sender",
  doneLabel: "Mark as done",
}

function NotificationDetailHeader({
  title,
  meta,
  icon,
  as: Heading = "h2",
  onMute,
  onDone,
  muteLabel = notificationDetailHeaderLabels.muteLabel,
  doneLabel = notificationDetailHeaderLabels.doneLabel,
  actions,
  className,
  ...props
}: NotificationDetailHeaderProps) {
  return (
    <header
      data-slot="notification-detail-header"
      className={cn("flex min-w-0 items-center gap-3", className)}
      {...props}
    >
      {icon && (
        <span data-slot="notification-detail-header-icon" className="flex shrink-0">
          {icon}
        </span>
      )}
      <div className="grid min-w-0 flex-1">
        <Heading dir="auto" className="text-title font-semibold tracking-tight [overflow-wrap:anywhere]">
          {title}
        </Heading>
        {meta && (
          <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {meta}
          </p>
        )}
      </div>
      {(actions || onMute || onDone) && (
        <div data-slot="notification-detail-header-actions" className="flex shrink-0 items-center gap-0.5">
          {actions}
          {onMute && (
            <IconButton label={muteLabel} onClick={onMute}>
              <BellOff aria-hidden />
            </IconButton>
          )}
          {onDone && (
            <IconButton label={doneLabel} onClick={onDone}>
              <Check aria-hidden />
            </IconButton>
          )}
        </div>
      )}
    </header>
  )
}

export { NotificationDetailHeader }
