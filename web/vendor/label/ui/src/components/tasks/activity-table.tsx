import type { ReactNode } from "react"
import { DataTable, type DataTableColumn, type DataTablePaging, type DataTableProps } from "../data-display/data-table"
import { formatRunTime, runIsoTime, type RunTimeLabels } from "./task-format"

export interface ActivityEntry {
  id: string
  at: number
  agent: string
  device: string
  note: string
  action: string
}

export interface ActivityTableLabels {
  time: string
  agent: string
  device: string
  note: string
  action: string
  whenLabels: RunTimeLabels
}

export const activityTableLabels: ActivityTableLabels = {
  time: "Time",
  agent: "Agent",
  device: "Device",
  note: "Note",
  action: "Action",
  whenLabels: {
    today: "Today",
    tomorrow: "Tomorrow",
    yesterday: "Yesterday",
    weekdays: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"],
    months: ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"],
  },
}

export interface ActivityTableProps extends Omit<
  DataTableProps<ActivityEntry>,
  "columns" | "rows" | "getRowId" | "paging" | "sort" | "onSortChange"
> {
  entries: readonly ActivityEntry[]
  paging: DataTablePaging
  now: number
  offsetMinutes?: number
  whenLabels?: Partial<RunTimeLabels>
  labels?: Partial<ActivityTableLabels>
  renderAction?: (entry: ActivityEntry) => ReactNode
}

function textCell(value: string, className?: string) {
  return (
    <span className={className ?? "block truncate"} title={value} dir="auto">
      {value}
    </span>
  )
}

const getRowId = (entry: ActivityEntry) => entry.id

function activityColumns(
  text: ActivityTableLabels,
  now: number,
  offsetMinutes: number,
  whenLabels: RunTimeLabels,
  renderAction: ((entry: ActivityEntry) => ReactNode) | undefined,
): DataTableColumn<ActivityEntry>[] {
  return [
    {
      id: "time",
      header: text.time,
      className: "w-36 whitespace-nowrap tabular-nums",
      cell: (entry) => (
        <time dateTime={runIsoTime(entry.at)} className="block truncate">
          {formatRunTime(entry.at, now, offsetMinutes, whenLabels)}
        </time>
      ),
    },
    { id: "agent", header: text.agent, className: "max-w-48", cell: (entry) => textCell(entry.agent) },
    { id: "device", header: text.device, className: "max-w-40", cell: (entry) => textCell(entry.device) },
    {
      id: "note",
      header: text.note,
      cell: (entry) => textCell(entry.note, "block [overflow-wrap:anywhere]"),
    },
    {
      id: "action",
      header: text.action,
      className: "max-w-56",
      cell: (entry) =>
        renderAction ? (
          renderAction(entry)
        ) : (
          <code className="block truncate font-mono text-xs text-agent" title={entry.action} dir="ltr">
            {entry.action}
          </code>
        ),
    },
  ]
}

function ActivityTable({
  entries,
  paging,
  now,
  offsetMinutes = 0,
  whenLabels,
  labels,
  renderAction,
  ...props
}: ActivityTableProps) {
  const text = { ...activityTableLabels, ...labels }
  const limit = Number.isFinite(paging.pageSize) && paging.pageSize >= 1 ? Math.floor(paging.pageSize) : 50
  const columns = activityColumns(text, now, offsetMinutes, { ...text.whenLabels, ...whenLabels }, renderAction)
  return (
    <DataTable
      data-slot="activity-table"
      columns={columns}
      rows={entries.slice(0, limit)}
      getRowId={getRowId}
      paging={paging}
      {...props}
    />
  )
}

export { ActivityTable }
