import { useMemo, type ReactNode } from "react"
import { DataTable, type DataTableColumn, type DataTablePaging, type DataTableProps } from "../data-display/data-table"
import { Empty } from "../empty"
import { Tag, type TagProps } from "../tag"
import { formatRunDuration } from "./skills-format"

export type RunResult = "ok" | "failed" | "running" | "cancelled"

export interface RunSummary {
  id: string
  label: string
  device: string
  startedText: string
  startedAt?: string
  durationMs?: number | null
  result: RunResult
}

export interface RunResultPillLabels {
  resultLabels: Record<RunResult, string>
}

export const runResultPillLabels: RunResultPillLabels = {
  resultLabels: {
    ok: "Succeeded",
    failed: "Failed",
    running: "Running",
    cancelled: "Cancelled",
  },
}

const resultTones = { ok: "ok", failed: "danger", running: "agent", cancelled: "neutral" } as const

export interface RunResultPillProps extends Omit<TagProps, "children" | "tone" | "shape"> {
  result: RunResult
  label?: string
  resultLabels?: Partial<Record<RunResult, string>>
}

function RunResultPill({ result, label, resultLabels, size = "md", ...props }: RunResultPillProps) {
  return (
    <Tag data-slot="run-result" data-result={result} tone={resultTones[result]} size={size} {...props}>
      {result === "running" && (
        <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-agent motion-safe:animate-pulse" />
      )}
      <span className="min-w-0 truncate">
        {label ?? resultLabels?.[result] ?? runResultPillLabels.resultLabels[result]}
      </span>
    </Tag>
  )
}

export interface RunListProps extends Omit<
  DataTableProps<RunSummary>,
  "columns" | "rows" | "getRowId" | "children" | "empty"
> {
  runs: readonly RunSummary[]
  onOpen?: (id: string) => void
  paging?: DataTablePaging
  empty?: ReactNode
  emptyTitle?: string
  resultLabels?: Partial<Record<RunResult, string>>
  headers?: Partial<Record<"run" | "device" | "started" | "took" | "result", string>>
  openLabel?: (run: string) => string
}

export interface RunListLabels {
  emptyTitle: string
  openLabel: (run: string) => string
  headers: Record<"run" | "device" | "started" | "took" | "result", string>
}

export const runListLabels: RunListLabels = {
  emptyTitle: "No runs yet",
  openLabel: (run) => `Open run ${run}`,
  headers: { run: "Run", device: "Device", started: "Started", took: "Took", result: "Result" },
}

interface ColumnOptions {
  onOpen?: (id: string) => void
  openLabel: (run: string) => string
  resultLabels?: Partial<Record<RunResult, string>>
  headers?: RunListProps["headers"]
}

function runColumns({ onOpen, openLabel, resultLabels, headers }: ColumnOptions): DataTableColumn<RunSummary>[] {
  return [
    {
      id: "run",
      header: headers?.run ?? runListLabels.headers.run,
      mono: true,
      cell: (run) =>
        onOpen ? (
          <button
            type="button"
            aria-label={openLabel(run.label)}
            className="max-w-full truncate rounded-xs underline-offset-2 outline-hidden not-disabled:hover:underline focus-visible:outline-2 focus-visible:outline-ring"
            onClick={() => onOpen(run.id)}
          >
            {run.label}
          </button>
        ) : (
          run.label
        ),
    },
    {
      id: "device",
      header: headers?.device ?? runListLabels.headers.device,
      cell: (run) => (
        <span dir="auto" className="block max-w-48 min-w-0 truncate" title={run.device}>
          {run.device}
        </span>
      ),
    },
    {
      id: "started",
      header: headers?.started ?? runListLabels.headers.started,
      cell: (run) => (
        <time dateTime={run.startedAt} className="whitespace-nowrap tabular-nums">
          {run.startedText}
        </time>
      ),
    },
    {
      id: "took",
      header: headers?.took ?? runListLabels.headers.took,
      align: "end",
      cell: (run) => <span className="whitespace-nowrap tabular-nums">{formatRunDuration(run.durationMs)}</span>,
    },
    {
      id: "result",
      header: headers?.result ?? runListLabels.headers.result,
      cell: (run) => <RunResultPill result={run.result} label={resultLabels?.[run.result]} />,
    },
  ]
}

function RunList({
  runs,
  onOpen,
  empty,
  emptyTitle = runListLabels.emptyTitle,
  resultLabels,
  headers,
  openLabel = runListLabels.openLabel,
  layout = "table",
  ...props
}: RunListProps) {
  const columns = runColumns({ onOpen, openLabel, resultLabels, headers })
  const emptyState = useMemo(() => empty ?? <Empty title={emptyTitle} />, [empty, emptyTitle])
  return (
    <DataTable
      data-slot="run-list"
      columns={columns}
      rows={runs}
      getRowId={(run) => run.id}
      empty={emptyState}
      layout={layout}
      {...props}
    />
  )
}

export { RunList, RunResultPill }
