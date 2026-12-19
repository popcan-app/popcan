import { Download, History, Pin, PinOff, Trash2 } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { IconButton } from "../button"
import { formatBytes } from "../data-display/files"
import { DataTable, type DataTableColumn, type DataTablePaging, type DataTableProps } from "../data-display/data-table"
import { Empty } from "../empty"
import { InlineConfirm } from "../inline-confirm"
import { Progress } from "../meter"
import { Tag } from "../tag"
import { clampPercent, formatBackupTime } from "./format"

export type BackupKind = "scheduled" | "manual" | "before-update"

export interface BackupEntry {
  id: string
  device: string
  name?: string
  takenAt: number
  size: number
  kind: BackupKind
  pinned?: boolean
}

export interface BackupRestoreState {
  id: string
  progress: number | null
}

export interface BackupTableLabels {
  table: string
  device: string
  taken: string
  size: string
  kind: string
  actions: string
  restore: string
  restoreQuestion: string
  restoreConfirm: string
  download: string
  delete: string
  deleteQuestion: string
  deleteConfirm: string
  pinned: string
  pin: string
  unpin: string
  pinnedDeleteReason: string
  restoring: string
  kinds: Record<BackupKind, string>
  today: string
  yesterday: string
  emptyTitle: string
}

export const backupTableLabels: BackupTableLabels = {
  table: "Backups",
  device: "Device",
  taken: "Taken",
  size: "Size",
  kind: "Kind",
  actions: "Actions",
  restore: "Restore",
  restoreQuestion: "Replace everything on the device?",
  restoreConfirm: "Restore",
  download: "Download",
  delete: "Delete",
  deleteQuestion: "Delete for good?",
  deleteConfirm: "Delete",
  pinned: "Pinned, never deleted",
  pin: "Pin",
  unpin: "Unpin",
  pinnedDeleteReason: "Unpin it first",
  restoring: "Restoring",
  kinds: { scheduled: "Scheduled", manual: "Manual", "before-update": "Before update" },
  today: "Today",
  yesterday: "Yesterday",
  emptyTitle: "No backups yet",
}

const kindTone = { scheduled: "neutral", manual: "primary", "before-update": "agent" } as const

const icons = { restore: <History />, delete: <Trash2 />, download: <Download />, pin: <Pin />, unpin: <PinOff /> }

export interface BackupTableProps extends Omit<
  DataTableProps<BackupEntry>,
  "label" | "columns" | "rows" | "getRowId" | "rowLabel" | "empty"
> {
  backups: readonly BackupEntry[]
  now: number
  timeZone?: string
  labels?: Partial<Omit<BackupTableLabels, "kinds">> & { kinds?: Partial<Record<BackupKind, string>> }
  restoring?: BackupRestoreState | null
  deletingId?: string | null
  onRestore?: (backup: BackupEntry) => void
  onDownload?: (backup: BackupEntry) => void
  onPin?: (backup: BackupEntry) => void
  onDelete?: (backup: BackupEntry) => void
  paging?: DataTablePaging
  empty?: ReactNode
  formatTime?: (backup: BackupEntry) => string
}

function RestoreProgress({ state, label }: { state: BackupRestoreState; label: string }) {
  const percent = clampPercent(state.progress)
  const text = percent === null ? label : `${percent}%`
  return (
    <span data-slot="backup-table-restoring" className="inline-flex min-w-0 items-center gap-1">
      <Progress value={percent} label={label} valueText={text} className="w-20" />
      <span aria-live="polite" className="min-w-8 text-end text-sm text-muted-foreground tabular-nums">
        {text}
      </span>
    </span>
  )
}

interface ColumnContext {
  labels: BackupTableLabels
  now: number
  locale: string
  timeZone: string | undefined
  restoring: BackupRestoreState | null | undefined
  deletingId: string | null | undefined
  formatTime: ((backup: BackupEntry) => string) | undefined
  onRestore: ((backup: BackupEntry) => void) | undefined
  onDownload: ((backup: BackupEntry) => void) | undefined
  onPin: ((backup: BackupEntry) => void) | undefined
  onDelete: ((backup: BackupEntry) => void) | undefined
}

function backupColumns({
  labels,
  now,
  locale,
  timeZone,
  restoring,
  deletingId,
  formatTime,
  onRestore,
  onDownload,
  onPin,
  onDelete,
}: ColumnContext): DataTableColumn<BackupEntry>[] {
  const busy = restoring != null
  return [
    {
      id: "pinned",
      header: labels.pinned,
      headerHidden: true,
      className: "w-7",
      cell: (row) =>
        row.pinned ? (
          <span data-slot="backup-table-pinned" title={labels.pinned} className="flex text-primary">
            <Pin aria-hidden className="size-3.5" />
            <span className="sr-only">{labels.pinned}</span>
          </span>
        ) : null,
    },
    {
      id: "device",
      header: labels.device,
      cell: (row) => (
        <span className="flex max-w-70 min-w-0 flex-col">
          <span className="truncate" dir="auto" title={row.device}>
            {row.device}
          </span>
          {row.name && (
            <span className="truncate text-xs text-muted-foreground" dir="auto" title={row.name}>
              {row.name}
            </span>
          )}
        </span>
      ),
    },
    {
      id: "kind",
      header: labels.kind,
      cell: (row) => (
        <Tag tone={kindTone[row.kind]} size="sm">
          <span className="truncate">{labels.kinds[row.kind]}</span>
        </Tag>
      ),
    },
    {
      id: "size",
      header: labels.size,
      align: "end",
      className: "whitespace-nowrap tabular-nums",
      cell: (row) => formatBytes(row.size),
    },
    {
      id: "taken",
      header: labels.taken,
      className: "whitespace-nowrap tabular-nums",
      cell: (row) =>
        formatTime
          ? formatTime(row)
          : formatBackupTime(row.takenAt, now, { locale, timeZone, today: labels.today, yesterday: labels.yesterday }),
    },
    {
      id: "actions",
      header: labels.actions,
      align: "end",
      className: "w-px whitespace-nowrap",
      cell: (row) =>
        restoring?.id === row.id ? (
          <RestoreProgress state={restoring} label={labels.restoring} />
        ) : (
          <span
            data-slot="backup-table-actions"
            className="inline-flex min-w-0 items-center justify-end gap-1 opacity-55 in-[tr:hover]:opacity-100 focus-within:opacity-100"
          >
            {onRestore && (
              <InlineConfirm
                label={labels.restore}
                icon={icons.restore}
                tone="primary"
                question={labels.restoreQuestion}
                confirmLabel={labels.restoreConfirm}
                disabled={busy}
                onConfirm={() => onRestore(row)}
              />
            )}
            {onDownload && (
              <IconButton label={labels.download} size="sm" onClick={() => onDownload(row)}>
                {icons.download}
              </IconButton>
            )}
            {onPin && (
              <IconButton label={row.pinned ? labels.unpin : labels.pin} size="sm" onClick={() => onPin(row)}>
                {row.pinned ? icons.unpin : icons.pin}
              </IconButton>
            )}
            {onDelete && (
              <InlineConfirm
                label={labels.delete}
                icon={icons.delete}
                question={labels.deleteQuestion}
                confirmLabel={labels.deleteConfirm}
                disabled={Boolean(row.pinned)}
                confirming={deletingId === row.id}
                title={row.pinned ? labels.pinnedDeleteReason : undefined}
                onConfirm={() => onDelete(row)}
              />
            )}
          </span>
        ),
    },
  ]
}

function BackupTable({
  backups,
  now,
  timeZone,
  labels: labelsProp,
  restoring,
  deletingId,
  onRestore,
  onDownload,
  onPin,
  onDelete,
  empty,
  formatTime,
  locale = "en-US",
  ...props
}: BackupTableProps) {
  const labels = { ...backupTableLabels, ...labelsProp, kinds: { ...backupTableLabels.kinds, ...labelsProp?.kinds } }
  const columns = backupColumns({
    labels,
    now,
    locale,
    timeZone,
    restoring,
    deletingId,
    formatTime,
    onRestore,
    onDownload,
    onPin,
    onDelete,
  })

  const emptyState = useMemo(() => empty ?? <Empty title={labels.emptyTitle} />, [empty, labels.emptyTitle])
  return (
    <DataTable
      data-slot="backup-table"
      label={labels.table}
      columns={columns}
      rows={backups}
      getRowId={(row) => row.id}
      empty={emptyState}
      locale={locale}
      {...props}
    />
  )
}

export { BackupTable }
