import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { StatusDot, type Status } from "./status-dot"

export type NoticeListProps = ComponentProps<"ul">

function NoticeList({ className, ...props }: NoticeListProps) {
  return <ul data-slot="notice-list" className={cn("grid min-w-0 gap-1", className)} {...props} />
}

export interface NoticeItemProps extends Omit<ComponentProps<"li">, "children" | "onSelect"> {
  status: Status
  statusLabel?: string
  action?: string
  href?: string
  onSelect?: () => void
  children: ReactNode
}

const rowClass = "squircle flex w-full min-w-0 items-start gap-3 rounded-lg p-3 text-start text-sm text-foreground"

function NoticeItem({ status, statusLabel, action, href, onSelect, className, children, ...props }: NoticeItemProps) {
  const content = (
    <>
      <span className="flex min-h-5 shrink-0 items-center">
        <StatusDot status={status} label={statusLabel ?? null} />
      </span>
      <span data-slot="notice-item-text" dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        {children}
      </span>
      {action && (
        <span
          data-slot="notice-item-action"
          dir="auto"
          className="max-w-[40%] shrink-0 truncate font-medium text-primary"
          title={action}
        >
          {action}
        </span>
      )}
    </>
  )
  return (
    <li data-slot="notice-item" data-status={status} className={cn("min-w-0", className)} {...props}>
      {href !== undefined ? (
        <a href={href} className={cn(rowClass, "hover:bg-hover")}>
          {content}
        </a>
      ) : onSelect ? (
        <button type="button" onClick={onSelect} className={cn(rowClass, "not-disabled:hover:bg-hover")}>
          {content}
        </button>
      ) : (
        <div className={rowClass}>{content}</div>
      )}
    </li>
  )
}

export { NoticeItem, NoticeList }
