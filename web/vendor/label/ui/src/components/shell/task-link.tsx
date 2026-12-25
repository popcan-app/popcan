import { CircleAlert, LoaderCircle, Plus } from "lucide-react"
import { Children, use, useMemo, type ComponentProps, type MouseEvent, type ReactNode } from "react"
import { IconButton } from "../button"
import { SourceListGroup, SourceListItem, type SourceListGroupProps } from "../source-list"
import { StatusDot } from "../status-dot"
import { SidebarPlaceContext } from "./shell-context"

export type TaskLinkState = "live" | "waiting" | "failed" | "done"

export interface TaskLinkLabels {
  liveLabel: string
  waitingLabel: string
  failedLabel: string
  doneLabel: string
}

export const taskLinkLabels: TaskLinkLabels = {
  liveLabel: "Working now",
  waitingLabel: "Waiting for you",
  failedLabel: "Failed",
  doneLabel: "Done",
}

const marks: Record<TaskLinkState, ReactNode> = {
  live: <LoaderCircle aria-hidden className="size-3.5 text-muted-foreground motion-safe:animate-spin" />,
  waiting: <StatusDot status="busy" label={null} className="mx-0.75 size-2 animate-none" />,
  failed: <CircleAlert aria-hidden className="size-3.5 text-danger" />,
  done: null,
}

export interface TaskLinkProps extends Partial<TaskLinkLabels> {
  title: string
  state: TaskLinkState
  time?: string
  detailed?: boolean
  selected?: boolean
  href?: string
  onClick?: (event: MouseEvent<HTMLElement>) => void
  className?: string
}

function TaskLink({
  title,
  state,
  time,
  detailed = false,
  selected,
  href,
  onClick,
  className,
  liveLabel = taskLinkLabels.liveLabel,
  waitingLabel = taskLinkLabels.waitingLabel,
  failedLabel = taskLinkLabels.failedLabel,
  doneLabel = taskLinkLabels.doneLabel,
}: TaskLinkProps) {
  const label = { live: liveLabel, waiting: waitingLabel, failed: failedLabel, done: doneLabel }[state]
  const mark = useMemo(
    () =>
      detailed ? (
        marks[state]
      ) : (
        <span data-slot="task-link-state" title={label} className="flex items-center">
          {marks[state]}
          <span className="sr-only">{label}</span>
        </span>
      ),
    [detailed, state, label],
  )
  return (
    <SourceListItem
      data-state={state}
      size={detailed ? "lg" : "nav"}
      label={title}
      description={detailed ? [label, time].filter(Boolean).join(" · ") : undefined}
      badge={mark}
      selected={selected}
      onClick={onClick}
      className={className}
      {...(href === undefined ? {} : { href })}
    />
  )
}

export interface TaskGroupLabels {
  groupLabel: string
  newLabel: string
  viewAllLabel: string
  viewAllName: string
  emptyLabel: string
}

export const taskGroupLabels: TaskGroupLabels = {
  groupLabel: "Tasks",
  newLabel: "New task",
  viewAllLabel: "View all",
  viewAllName: "View all tasks",
  emptyLabel: "No tasks yet",
}

export interface TaskGroupProps
  extends Omit<SourceListGroupProps, "label" | "action" | "children">, Partial<TaskGroupLabels> {
  onNew: () => void
  onViewAll?: ComponentProps<"a">["onClick"] & ComponentProps<"button">["onClick"]
  viewAllHref?: string
  viewAllSelected?: boolean
  children?: ReactNode
}

function TaskGroup({
  onNew,
  onViewAll,
  viewAllHref,
  viewAllSelected,
  groupLabel = taskGroupLabels.groupLabel,
  newLabel = taskGroupLabels.newLabel,
  viewAllLabel = taskGroupLabels.viewAllLabel,
  viewAllName = taskGroupLabels.viewAllName,
  emptyLabel = taskGroupLabels.emptyLabel,
  children,
  ...props
}: TaskGroupProps) {
  const { close } = use(SidebarPlaceContext)
  const add = useMemo(
    () => (
      <IconButton
        label={newLabel}
        size="sm"
        onClick={() => {
          close()
          onNew()
        }}
        className="-my-1 -me-1 large:size-9 large:px-0 large:[&_[data-slot=icon-button-label]]:hidden"
      >
        <Plus aria-hidden />
      </IconButton>
    ),
    [newLabel, onNew, close],
  )
  return (
    <SourceListGroup data-slot="task-group" label={groupLabel} action={add} {...props}>
      {Children.toArray(children).length > 0 ? (
        children
      ) : (
        <li className="px-2 py-1.5 text-sm text-muted-foreground">{emptyLabel}</li>
      )}
      <SourceListItem
        size="nav"
        label={viewAllLabel}
        aria-label={viewAllName}
        selected={viewAllSelected}
        onClick={onViewAll}
        className="text-muted-foreground not-disabled:hover:text-foreground aria-[current=page]:text-foreground"
        {...(viewAllHref === undefined ? {} : { href: viewAllHref })}
      />
    </SourceListGroup>
  )
}

export { TaskGroup, TaskLink }
