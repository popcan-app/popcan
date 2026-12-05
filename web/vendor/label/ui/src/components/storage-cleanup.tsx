import { ChevronRight, TriangleAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Checkbox } from "./checkbox"
import { LoadMore } from "./comms/load-more"
import { formatBytes } from "./data-display/files"
import { InlineConfirm } from "./inline-confirm"
import { Progress } from "./meter"
import { Skeleton } from "./skeleton"

export type CleanupKind = "snapshots" | "logs" | "caches" | "artifacts" | "recordings" | "traffic" | "other"

export interface CleanupItem {
  id: string
  label: string
  description?: string
  bytes: number
  kind?: CleanupKind
  disabledReason?: string
}

export type CleanupStatus = "idle" | "running" | "done" | "error"

export interface StorageCleanupLabels {
  list: string
  selectAll: string
  total: (selectedSize: string, count: number) => string
  nothing: string
  cleanUp: string
  confirm: (count: number, size: string) => string
  confirmAction: string
  cancel: string
  running: string
  done: (freed: string) => string
  error: string
  more: (count: number) => string
  loadMore: string
  progress: string
}

export const storageCleanupLabels: StorageCleanupLabels = {
  list: "What can go",
  selectAll: "Select all",
  total: (size, count) => `${size} in ${count} ${count === 1 ? "item" : "items"}`,
  nothing: "Nothing to clean up.",
  cleanUp: "Clean up",
  confirm: (count, size) => `Delete ${count} ${count === 1 ? "item" : "items"}, ${size}? This cannot be undone.`,
  confirmAction: "Delete",
  cancel: "Cancel",
  running: "Cleaning up…",
  done: (freed) => `Freed ${freed}.`,
  error: "Cleanup failed.",
  more: (count) => `${count} more not shown and not cleaned up`,
  loadMore: "Show more",
  progress: "Cleanup progress",
}

export const defaultMaxCleanupItems = 50

export function safeBytes(bytes: number): number {
  return Number.isFinite(bytes) && bytes > 0 ? bytes : 0
}

export function cleanupTotal(items: readonly CleanupItem[], selected: readonly string[]): number {
  const ids = new Set(selected)
  return items.reduce((sum, item) => (ids.has(item.id) && !item.disabledReason ? sum + safeBytes(item.bytes) : sum), 0)
}

export interface StorageCleanupProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  items: readonly CleanupItem[]
  selected?: readonly string[]
  defaultSelected?: readonly string[]
  onSelectedChange?: (ids: string[]) => void
  onCleanUp: (selectedIds: string[]) => void
  status?: CleanupStatus
  progress?: number | null
  freedBytes?: number
  error?: string
  loading?: boolean
  disabledReason?: string
  title?: ReactNode
  description?: ReactNode
  framed?: boolean
  maxItems?: number
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  formatSize?: (bytes: number) => string
  labels?: Partial<StorageCleanupLabels>
}

function StorageCleanup({
  items,
  selected: selectedProp,
  defaultSelected,
  onSelectedChange,
  onCleanUp,
  status = "idle",
  progress = null,
  freedBytes,
  error,
  loading = false,
  disabledReason,
  title,
  description,
  framed = true,
  maxItems = defaultMaxCleanupItems,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  formatSize = formatBytes,
  labels: labelOverrides,
  className,
  ...props
}: StorageCleanupProps) {
  const titleId = useId()
  const reasonId = useId()
  const labels = { ...storageCleanupLabels, ...labelOverrides }
  const cap = Number.isFinite(maxItems) ? Math.max(1, Math.trunc(maxItems)) : defaultMaxCleanupItems
  const shown = items.slice(0, cap)
  const hiddenCount = items.length - shown.length
  const selectable = shown.filter((item) => !item.disabledReason)
  const [rawSelected, setSelected] = useControllable<readonly string[]>(
    selectedProp,
    defaultSelected ?? selectable.map((item) => item.id),
    onSelectedChange ? (next) => onSelectedChange([...next]) : undefined,
  )
  const selectableIds = new Set(selectable.map((item) => item.id))
  const selected = rawSelected.filter((id) => selectableIds.has(id))
  const chosen = new Set(selected)
  const total = cleanupTotal(shown, selected)
  const running = status === "running"
  const busy = running || loading
  const allChecked = selectable.length > 0 && selected.length === selectable.length
  const someChecked = selected.length > 0 && !allChecked
  const blocked = Boolean(disabledReason)
  const toggle = (id: string, on: boolean) =>
    setSelected(on ? [...selected.filter((s) => s !== id), id] : selected.filter((s) => s !== id))

  return (
    <section
      data-slot="storage-cleanup"
      data-status={status}
      aria-labelledby={title ? titleId : undefined}
      aria-busy={busy || undefined}
      className={cn(
        "grid min-w-0 gap-2.5",
        framed && "squircle rounded-xl bg-surface p-3 inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      {(title || description) && (
        <div className="grid min-w-0 gap-0.5">
          {title && (
            <h3 id={titleId} dir="auto" className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
              {title}
            </h3>
          )}
          {description && (
            <p dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {description}
            </p>
          )}
        </div>
      )}
      {loading ? (
        <div data-slot="storage-cleanup-loading" className="grid min-w-0 gap-2">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : items.length === 0 ? (
        <p data-slot="storage-cleanup-empty" className="min-w-0 text-sm text-muted-foreground">
          {labels.nothing}
        </p>
      ) : (
        <>
          <label className="flex min-h-7 min-w-0 items-center gap-2 text-xs text-muted-foreground">
            <Checkbox
              checked={allChecked ? true : someChecked ? "indeterminate" : false}
              disabled={running || selectable.length === 0}
              onCheckedChange={(value) => setSelected(value === true ? selectable.map((item) => item.id) : [])}
            />
            <span className="min-w-0 flex-1 truncate">{labels.selectAll}</span>
          </label>
          <ul
            data-slot="storage-cleanup-list"
            aria-label={labels.list}
            className="grid min-w-0 divide-y divide-border rounded-lg border border-border"
          >
            {shown.map((item) => (
              <CleanupRow
                key={item.id}
                item={item}
                checked={chosen.has(item.id)}
                disabled={running || Boolean(item.disabledReason)}
                sizeText={formatSize(safeBytes(item.bytes))}
                onCheckedChange={(on) => toggle(item.id, on)}
              />
            ))}
          </ul>
          <LoadMore
            data-slot="storage-cleanup-more"
            className="justify-start px-0 py-0"
            summary={hiddenCount > 0 ? labels.more(hiddenCount) : undefined}
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loading={loadingMore}
            label={labels.loadMore}
          />
        </>
      )}
      {running && (
        <Progress
          value={progress === null || !Number.isFinite(progress) ? null : Math.min(1, Math.max(0, progress))}
          max={1}
          label={labels.progress}
        />
      )}
      <div
        data-slot="storage-cleanup-footer"
        className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1.5"
      >
        <span
          data-slot="storage-cleanup-total"
          className="min-w-0 text-sm font-semibold tabular-nums [overflow-wrap:anywhere]"
        >
          {loading ? "" : labels.total(formatSize(total), selected.length)}
        </span>
        <InlineConfirm
          label={labels.cleanUp}
          question={labels.confirm(selected.length, formatSize(total))}
          confirmLabel={labels.confirmAction}
          cancelLabel={labels.cancel}
          confirming={running}
          disabled={busy || blocked || selected.length === 0}
          triggerDescribedBy={disabledReason ? reasonId : undefined}
          onConfirm={() => onCleanUp([...selected])}
        />
      </div>
      {disabledReason && (
        <p
          id={reasonId}
          data-slot="storage-cleanup-reason"
          dir="auto"
          className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
        >
          {disabledReason}
        </p>
      )}
      <p
        data-slot="storage-cleanup-status"
        role="status"
        className={cn(
          "min-w-0 text-xs [overflow-wrap:anywhere] empty:hidden",
          status === "error" ? "text-danger" : status === "done" ? "text-ok" : "text-muted-foreground",
        )}
      >
        {status === "running"
          ? labels.running
          : status === "done"
            ? labels.done(formatSize(safeBytes(freedBytes ?? 0)))
            : status === "error"
              ? (error ?? labels.error)
              : ""}
      </p>
    </section>
  )
}

interface CleanupRowProps {
  item: CleanupItem
  checked: boolean
  disabled: boolean
  sizeText: string
  onCheckedChange: (checked: boolean) => void
}

function CleanupRow({ item, checked, disabled, sizeText, onCheckedChange }: CleanupRowProps) {
  const descriptionId = useId()
  const note = item.disabledReason ?? item.description
  return (
    <li data-slot="storage-cleanup-item" data-kind={item.kind ?? "other"} className="min-w-0">
      <label className="flex min-h-9.5 min-w-0 items-center gap-2.5 px-2.5 py-1.5 text-sm">
        <Checkbox
          checked={checked}
          disabled={disabled}
          aria-describedby={note ? descriptionId : undefined}
          onCheckedChange={(value) => onCheckedChange(value === true)}
        />
        <span className="grid min-w-0 flex-1 gap-px">
          <span dir="auto" title={item.label} className="min-w-0 truncate">
            {item.label}
          </span>
          {note && (
            <span
              id={descriptionId}
              dir="auto"
              className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
            >
              {note}
            </span>
          )}
        </span>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{sizeText}</span>
      </label>
    </li>
  )
}

export interface CleanupNoticeProps extends Omit<ComponentProps<"button">, "children"> {
  message: string
  actionLabel?: string
}

export interface CleanupNoticeLabels {
  actionLabel: string
}

export const cleanupNoticeLabels: CleanupNoticeLabels = {
  actionLabel: "Clean up",
}

function CleanupNotice({
  message,
  actionLabel = cleanupNoticeLabels.actionLabel,
  className,
  type = "button",
  ...props
}: CleanupNoticeProps) {
  return (
    <button
      data-slot="cleanup-notice"
      type={type}
      className={cn(
        "squircle flex min-w-0 items-center gap-1.5 rounded-xl bg-warn-soft px-2.5 py-2 text-start text-xs text-warn shadow-raise disabled:opacity-45 [&_svg]:size-3.5 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      <TriangleAlert aria-hidden />
      <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        {message}
      </span>
      <b className="max-w-[45%] truncate font-semibold">{actionLabel}</b>
      <ChevronRight aria-hidden className="rtl:-scale-x-100" />
    </button>
  )
}

export { CleanupNotice, StorageCleanup }
