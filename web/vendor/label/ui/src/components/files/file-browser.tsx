import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, ChevronsUpDown } from "lucide-react"
import { useRef, useState, type ComponentProps, type KeyboardEvent, type MouseEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Checkbox } from "../checkbox"
import { Empty } from "../empty"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import {
  ariaSortOf,
  formatCount,
  nextSort,
  pageInfo,
  selectionOf,
  selectAll,
  toggleAll,
  toggleOne,
  type SortState,
} from "../data-display/table"
import { FileActionsMenu, type FileAction, type FileActionsMenuLabels } from "./file-actions-menu"
import { FileActorIcon, FileIcon, FileThumb } from "./file-icon"
import {
  filterFiles,
  formatModified,
  formatSize,
  sortFiles,
  type FileActor,
  type FileEntry,
  type FileSortColumn,
} from "./file-model"
import { columnsFromTops, moveGridIndex } from "./grid-keys"

export interface FileBrowserLabels {
  name: string
  size: string
  modified: string
  selectAll: string
  sensitive: string
  folder: string
  previousPage: string
  nextPage: string
  madeByText: (actor: FileActor) => string
  selectText: (entry: FileEntry) => string
  empty: string
  filteredEmpty: string
  rangeText: (range: { from: string; to: string; total: string }) => string
  cappedText: (range: { shown: string; total: string }) => string
  itemCount: (count: number) => string
}

export const fileBrowserLabels: FileBrowserLabels = {
  name: "Name",
  size: "Size",
  modified: "Modified",
  selectAll: "Select all",
  sensitive: "Sensitive",
  folder: "Folder",
  previousPage: "Previous page",
  nextPage: "Next page",
  madeByText: (actor) => `Made by ${actor.label}`,
  selectText: (entry) => `Select ${entry.name}`,
  empty: "No files",
  filteredEmpty: "No matches",
  rangeText: ({ from, to, total }) => `${from}–${to} of ${total}`,
  cappedText: ({ shown, total }) => `Showing ${shown} of ${total}`,
  itemCount: (count) => (count === 1 ? "1 item" : `${count} items`),
}

export interface FilePaging {
  page: number
  pageSize: number
  onPageChange: (page: number) => void
}

export interface FileViewProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  entries: readonly FileEntry[]
  selectedId?: string | null
  onSelect?: (entry: FileEntry) => void
  onOpen?: (entry: FileEntry) => void
  checkedIds?: readonly string[]
  onCheckedIdsChange?: (ids: string[]) => void
  now: number
  offsetMinutes?: number
  formatDate?: (at: number | undefined) => string
  madeByText?: (actor: FileActor) => string
  selectText?: (entry: FileEntry) => string
  fileActions?: readonly FileAction[] | ((entry: FileEntry) => readonly FileAction[])
  onAction?: (action: FileAction, entryId: string) => void
  actionLabels?: Partial<FileActionsMenuLabels>
  loading?: boolean
  labels?: Partial<FileBrowserLabels>
}

const folderActions: readonly FileAction[] = ["open", "rename", "copy", "move", "delete"]
const itemActions: readonly FileAction[] = ["download", "rename", "copy", "move", "delete"]

export function entryActions(
  entry: FileEntry,
  actions: FileViewProps["fileActions"],
  onAction: FileViewProps["onAction"],
): readonly FileAction[] {
  if (!onAction) return []
  if (typeof actions === "function") return actions(entry)
  return actions ?? (entry.kind === "folder" ? folderActions : itemActions)
}

type ListOnlyProps = "now" | "offsetMinutes" | "formatDate" | "madeByText" | "selectText"

export interface FileGridProps extends Omit<FileViewProps, ListOnlyProps> {
  columns?: number
  pageRows?: number
}

export interface FileListProps extends FileViewProps {
  sort?: SortState | null
  onSortChange?: (sort: SortState | null) => void
}

function openOnEnter(entry: FileEntry, onOpen: ((entry: FileEntry) => void) | undefined) {
  return (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.key !== "Enter" || entry.kind !== "folder" || !onOpen) return
    event.preventDefault()
    onOpen(entry)
  }
}

const sortIcons = { ascending: ArrowUp, descending: ArrowDown, none: ChevronsUpDown } as const

const listColumns: readonly { id: FileSortColumn; label: "name" | "size" | "modified"; end?: boolean }[] = [
  { id: "name", label: "name" },
  { id: "size", label: "size", end: true },
  { id: "modified", label: "modified" },
]

const wideOnly = "@max-md/file-list:hidden"

const nameButton =
  "flex min-h-9 w-full min-w-0 items-center gap-2.5 rounded-md text-start outline-hidden focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"

function FileList({
  label,
  entries,
  selectedId,
  onSelect,
  onOpen,
  checkedIds,
  onCheckedIdsChange,
  now,
  offsetMinutes,
  formatDate,
  madeByText,
  selectText,
  fileActions,
  onAction,
  actionLabels,
  loading = false,
  labels,
  sort,
  onSortChange,
  className,
  ...props
}: FileListProps) {
  const text = { ...fileBrowserLabels, ...labels }
  const madeBy = madeByText ?? text.madeByText
  const selectLabel = selectText ?? text.selectText
  const checkable = onCheckedIdsChange !== undefined
  const checked = checkedIds ?? []
  const chosen = new Set(checked)
  const ids = entries.map((entry) => entry.id)
  const allState = selectionOf(ids, checked)
  const dateOf = formatDate ?? ((at: number | undefined) => formatModified(at, { now, offsetMinutes }))
  const actions = onAction !== undefined

  return (
    <div data-slot="file-list" className={cn("@container/file-list min-w-0", className)} {...props}>
      <table
        aria-label={label}
        aria-busy={loading || undefined}
        className="w-full min-w-0 table-fixed border-separate border-spacing-0 text-sm"
      >
        <colgroup>
          {checkable && <col className="w-9" />}
          <col />
          <col className="w-22" />
          <col className={cn("w-26", wideOnly)} />
          {actions && <col className="w-9" />}
        </colgroup>
        <thead>
          <tr className="text-2xs font-semibold tracking-[0.04em] text-muted-foreground uppercase">
            {checkable && (
              <th scope="col" className="h-7.5 ps-1.5 pe-1 text-start">
                <Checkbox
                  aria-label={text.selectAll}
                  checked={allState}
                  disabled={ids.length === 0 || loading}
                  onCheckedChange={() => onCheckedIdsChange?.(toggleAll(ids, checked))}
                />
              </th>
            )}
            {listColumns.map((column) => {
              const ariaSort = ariaSortOf(sort, column.id)
              const SortIcon = sortIcons[ariaSort]
              const header = text[column.label]
              return (
                <th
                  key={column.id}
                  scope="col"
                  aria-sort={onSortChange ? ariaSort : undefined}
                  className={cn(
                    "h-7.5 px-1",
                    column.end ? "text-end" : "text-start",
                    column.id === "modified" && wideOnly,
                  )}
                >
                  {onSortChange ? (
                    <button
                      type="button"
                      data-slot="file-list-sort"
                      onClick={() => onSortChange(nextSort(sort, column.id))}
                      className={cn(
                        "-mx-1.5 inline-flex min-h-6 max-w-full min-w-0 items-center gap-1 rounded-sm px-1.5 outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring",
                        ariaSort !== "none" && "text-foreground",
                        column.end && "flex-row-reverse",
                      )}
                    >
                      <span className="truncate" title={header}>
                        {header}
                      </span>
                      <SortIcon aria-hidden className={cn("size-3 shrink-0", ariaSort === "none" && "opacity-50")} />
                    </button>
                  ) : (
                    <span className="block truncate" title={header}>
                      {header}
                    </span>
                  )}
                </th>
              )
            })}
            {actions && <th scope="col" aria-hidden />}
          </tr>
        </thead>
        <tbody>
          {loading
            ? Array.from({ length: 6 }, (_, index) => (
                <tr key={index} data-slot="file-list-row" data-state="loading">
                  {checkable && <td className="h-10 ps-1.5" />}
                  <td className="h-10 px-1">
                    <Skeleton className="w-3/4" />
                  </td>
                  <td className="h-10 px-1">
                    <Skeleton className="ms-auto w-10" />
                  </td>
                  <td className={cn("h-10 px-1", wideOnly)}>
                    <Skeleton className="w-14" />
                  </td>
                  {actions && <td />}
                </tr>
              ))
            : entries.map((entry) => {
                const isChecked = chosen.has(entry.id)
                const isSelected = entry.id === selectedId
                return (
                  <tr
                    key={entry.id}
                    data-slot="file-list-row"
                    data-kind={entry.kind}
                    data-state={isChecked ? "checked" : isSelected ? "selected" : undefined}
                    className="group/row [&>td]:first:rounded-s-lg [&>td]:last:rounded-e-lg hover:[&>td]:bg-hover data-[state=checked]:[&>td]:bg-primary-soft data-[state=selected]:[&>td]:bg-selected"
                  >
                    {checkable && (
                      <td className="h-10 ps-1.5 pe-1 align-middle">
                        <Checkbox
                          aria-label={selectLabel(entry)}
                          checked={isChecked}
                          onCheckedChange={(value) =>
                            onCheckedIdsChange?.(toggleOne(checked, entry.id, value === true))
                          }
                        />
                      </td>
                    )}
                    <td className="h-10 min-w-0 px-1 align-middle">
                      <button
                        type="button"
                        data-slot="file-list-name"
                        aria-current={isSelected || undefined}
                        onClick={() => onSelect?.(entry)}
                        onDoubleClick={() => entry.kind === "folder" && onOpen?.(entry)}
                        onKeyDown={openOnEnter(entry, onOpen)}
                        className={nameButton}
                      >
                        {entry.kind === "image" ? (
                          <FileThumb name={entry.name} src={entry.thumbnailSrc} className="size-7.5" />
                        ) : (
                          <FileIcon name={entry.name} kind={entry.kind} />
                        )}
                        <span className="min-w-0 truncate" dir="auto" title={entry.name}>
                          {entry.name}
                        </span>
                        {entry.madeBy && <FileActorIcon actor={entry.madeBy} label={madeBy(entry.madeBy)} />}
                        {entry.sensitive && <Tag tone="warn">{text.sensitive}</Tag>}
                      </button>
                    </td>
                    <td className="truncate px-1 text-end text-muted-foreground tabular-nums">
                      {entry.kind === "folder" ? "—" : formatSize(entry.size)}
                    </td>
                    <td className={cn("truncate px-1 text-muted-foreground tabular-nums", wideOnly)}>
                      {dateOf(entry.modifiedAt)}
                    </td>
                    {actions && (
                      <td className="pe-1.5 text-end align-middle">
                        <FileActionsMenu
                          entryId={entry.id}
                          name={entry.name}
                          actions={entryActions(entry, fileActions, onAction)}
                          onAction={onAction}
                          labels={actionLabels}
                        />
                      </td>
                    )}
                  </tr>
                )
              })}
        </tbody>
      </table>
    </div>
  )
}

const gridOption = '[data-slot="file-grid-cell"][role="option"]'

function measuredColumns(grid: HTMLElement): number {
  const cells = [...grid.querySelectorAll<HTMLElement>(gridOption)]
  return columnsFromTops(cells.map((cell) => cell.offsetTop))
}

function options(grid: HTMLElement): HTMLElement[] {
  return [...grid.querySelectorAll<HTMLElement>(gridOption)]
}

function fromInside(event: MouseEvent<HTMLElement>): boolean {
  return event.target instanceof Node && event.currentTarget.contains(event.target)
}

export function gridKeyShortcuts(actions: readonly FileAction[]): string | undefined {
  const keys = [
    ...(actions.length > 0 ? ["Shift+F10"] : []),
    ...(actions.includes("rename") ? ["F2"] : []),
    ...(actions.includes("delete") ? ["Delete"] : []),
  ]
  return keys.length > 0 ? keys.join(" ") : undefined
}

function gridProps({
  now: _now,
  offsetMinutes: _offsetMinutes,
  formatDate: _formatDate,
  madeByText: _madeByText,
  selectText: _selectText,
  ...rest
}: FileViewProps): Omit<FileViewProps, ListOnlyProps> {
  return rest
}

function FileGrid({
  label,
  entries,
  selectedId,
  onSelect,
  onOpen,
  checkedIds,
  onCheckedIdsChange,
  fileActions,
  onAction,
  actionLabels,
  loading = false,
  labels,
  columns,
  pageRows = 3,
  className,
  style,
  onKeyDown,
  ...props
}: FileGridProps) {
  const text = { ...fileBrowserLabels, ...labels }
  const checkable = onCheckedIdsChange !== undefined
  const checked = checkedIds ?? []
  const chosen = new Set(checked)
  const gridRef = useRef<HTMLDivElement>(null)
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [menuId, setMenuId] = useState<string | null>(null)
  const fixedColumns =
    columns !== undefined && Number.isFinite(columns) && columns >= 1 ? Math.min(24, Math.floor(columns)) : undefined
  const activeId =
    entries.find((entry) => entry.id === focusedId)?.id ??
    entries.find((entry) => entry.id === selectedId)?.id ??
    entries[0]?.id

  const focusEntry = (grid: HTMLElement, index: number) => {
    const target = options(grid)[index]
    const entry = entries[index]
    if (!target || !entry) return
    setFocusedId(entry.id)
    target.focus()
    target.scrollIntoView({ block: "nearest", inline: "nearest" })
  }

  const toggle = (entry: FileEntry) => onCheckedIdsChange?.(toggleOne(checked, entry.id, !chosen.has(entry.id)))

  const activate = (entry: FileEntry) => {
    if (entry.kind === "folder" && onOpen) onOpen(entry)
    else onSelect?.(entry)
  }

  const handleKey = (event: KeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented || !(event.target instanceof HTMLElement)) return
    if (event.target.getAttribute("role") !== "option") return
    const grid = event.currentTarget
    const index = options(grid).indexOf(event.target)
    const entry = entries[index]
    if (index === -1 || !entry) return
    const actions = entryActions(entry, fileActions, onAction)
    const command = (() => {
      if (event.key === "ContextMenu" || (event.key === "F10" && event.shiftKey)) {
        return actions.length > 0 ? () => setMenuId(entry.id) : null
      }
      if (event.key === "F2") return actions.includes("rename") ? () => onAction?.("rename", entry.id) : null
      if (event.key === "Delete") return actions.includes("delete") ? () => onAction?.("delete", entry.id) : null
      if (event.key === "Enter") return () => activate(entry)
      if (event.key === " ") return () => (checkable ? toggle(entry) : onSelect?.(entry))
      if (event.key === "Escape") return checkable && checked.length > 0 ? () => onCheckedIdsChange?.([]) : null
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "a") {
        return checkable
          ? () =>
              onCheckedIdsChange?.(
                selectAll(
                  entries.map((item) => item.id),
                  checked,
                ),
              )
          : null
      }
      return null
    })()
    if (command) {
      event.preventDefault()
      command()
      return
    }
    const next = moveGridIndex(
      index,
      {
        key: event.key,
        ctrlKey: event.ctrlKey,
        metaKey: event.metaKey,
        rtl: getComputedStyle(grid).direction === "rtl",
      },
      { count: entries.length, columns: fixedColumns ?? measuredColumns(grid), pageRows },
    )
    if (next === null) return
    event.preventDefault()
    focusEntry(grid, next)
  }

  return (
    <div
      ref={gridRef}
      data-slot="file-grid"
      role="listbox"
      aria-label={label}
      aria-multiselectable={checkable || undefined}
      aria-busy={loading || undefined}
      data-columns={fixedColumns}
      onKeyDown={handleKey}
      className={cn(
        "grid min-w-0 gap-2.5 py-1",
        fixedColumns === undefined && "grid-cols-[repeat(auto-fill,minmax(8rem,1fr))]",
        className,
      )}
      style={
        fixedColumns === undefined
          ? style
          : { gridTemplateColumns: `repeat(${fixedColumns}, minmax(0, 1fr))`, ...style }
      }
      {...props}
    >
      {loading
        ? Array.from({ length: 8 }, (_, index) => (
            <div key={index} aria-hidden data-slot="file-grid-cell" data-state="loading" className="grid gap-1.5 p-2">
              <Skeleton className="aspect-square h-auto w-full rounded-lg-plus" />
              <Skeleton className="w-3/4" />
            </div>
          ))
        : entries.map((entry, index) => {
            const isChecked = chosen.has(entry.id)
            const isSelected = entry.id === selectedId
            const isActive = entry.id === activeId
            const actions = entryActions(entry, fileActions, onAction)
            return (
              <div key={entry.id} role="none" className="group/cell relative min-w-0">
                <div
                  role="option"
                  data-slot="file-grid-cell"
                  data-kind={entry.kind}
                  data-state={isChecked ? "checked" : isSelected ? "selected" : undefined}
                  aria-selected={checkable ? isChecked : isSelected}
                  aria-current={(checkable && isSelected) || undefined}
                  aria-keyshortcuts={gridKeyShortcuts(actions)}
                  tabIndex={isActive ? 0 : -1}
                  onFocus={(event) => {
                    if (event.target === event.currentTarget && focusedId !== entry.id) setFocusedId(entry.id)
                  }}
                  onClick={(event) => {
                    if (!fromInside(event)) return
                    setFocusedId(entry.id)
                    onSelect?.(entry)
                  }}
                  onDoubleClick={(event) => {
                    if (fromInside(event) && entry.kind === "folder") onOpen?.(entry)
                  }}
                  onContextMenu={(event) => {
                    if (!fromInside(event) || actions.length === 0) return
                    event.preventDefault()
                    setFocusedId(entry.id)
                    setMenuId(entry.id)
                  }}
                  className="grid min-w-0 gap-1 rounded-xl p-2 text-start text-sm outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring data-[state=checked]:bg-primary-soft data-[state=selected]:bg-selected"
                >
                  {entry.kind === "image" ? (
                    <FileThumb name={entry.name} src={entry.thumbnailSrc} shape="wide" />
                  ) : (
                    <FileIcon
                      name={entry.name}
                      kind={entry.kind}
                      size="lg"
                      className="aspect-4/3 h-auto w-full rounded-lg-plus"
                    />
                  )}
                  <span className="flex min-w-0 items-center gap-1">
                    <span className="min-w-0 truncate" dir="auto" title={entry.name}>
                      {entry.name}
                    </span>
                    {entry.sensitive && <Tag tone="warn">{text.sensitive}</Tag>}
                  </span>
                  <span className="truncate text-muted-foreground tabular-nums">
                    {entry.kind === "folder" ? text.folder : formatSize(entry.size)}
                  </span>
                </div>
                {checkable && (
                  <span
                    aria-hidden
                    className={cn(
                      "absolute start-2.5 top-2.5 grid size-6 place-items-center opacity-0 group-hover/cell:opacity-100 group-has-focus-visible/cell:opacity-100",
                      isChecked && "opacity-100",
                    )}
                  >
                    <Checkbox
                      tabIndex={-1}
                      checked={isChecked}
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={(event) => event.stopPropagation()}
                      onCheckedChange={(value) => onCheckedIdsChange?.(toggleOne(checked, entry.id, value === true))}
                    />
                  </span>
                )}
                {actions.length > 0 && onAction && (
                  <span className="absolute end-2 top-2">
                    <FileActionsMenu
                      aria-hidden
                      tabIndex={-1}
                      entryId={entry.id}
                      name={entry.name}
                      actions={actions}
                      onAction={onAction}
                      labels={actionLabels}
                      open={menuId === entry.id}
                      onOpenChange={(open) => setMenuId(open ? entry.id : null)}
                      onCloseAutoFocus={(event) => {
                        event.preventDefault()
                        const grid = gridRef.current
                        if (grid) options(grid)[index]?.focus()
                      }}
                    />
                  </span>
                )}
              </div>
            )
          })}
    </div>
  )
}

export type FileBrowserView = "list" | "grid"

export interface FileBrowserProps extends FileListProps {
  view?: FileBrowserView
  columns?: number
  pageRows?: number
  query?: string
  showSystem?: boolean
  paging?: FilePaging
  maxItems?: number
  empty?: ReactNode
  filteredEmpty?: ReactNode
  asleep?: ReactNode
  error?: ReactNode
  rangeText?: (range: { from: string; to: string; total: string }) => string
  cappedText?: (range: { shown: string; total: string }) => string
}

function FileBrowser({
  view = "list",
  entries,
  query = "",
  showSystem = false,
  sort,
  paging,
  maxItems = 500,
  empty,
  filteredEmpty,
  asleep,
  error,
  loading = false,
  rangeText,
  cappedText,
  labels,
  columns,
  pageRows: gridPageRows,
  className,
  ...props
}: FileBrowserProps) {
  const text = { ...fileBrowserLabels, ...labels }
  const range = rangeText ?? text.rangeText
  const capped = cappedText ?? text.cappedText
  const visible = filterFiles(entries, { query, showSystem })
  const sorted = sortFiles(visible, sort)
  const cap = Number.isFinite(maxItems) ? Math.max(0, Math.floor(maxItems)) : 500
  const info = paging ? pageInfo(paging.page, paging.pageSize, sorted.length) : null
  const pageRows = info ? sorted.slice(Math.max(0, info.from - 1), info.to) : sorted
  const rows = pageRows.slice(0, cap)
  const state = error
    ? "error"
    : loading
      ? "loading"
      : sorted.length > 0
        ? "ready"
        : query.trim() !== "" && entries.some((entry) => showSystem || !entry.system)
          ? "filtered"
          : "empty"

  const shared = { ...props, entries: rows, loading, labels }

  return (
    <div
      data-slot="file-browser"
      data-view={view}
      data-state={state}
      data-asleep={asleep ? true : undefined}
      className={cn("flex min-w-0 flex-col gap-1", className)}
    >
      {asleep && (
        <div data-slot="file-browser-asleep" className="min-w-0 pb-1">
          {asleep}
        </div>
      )}
      {state === "error" ? (
        <div data-slot="file-browser-error" className="min-w-0">
          {error}
        </div>
      ) : state === "filtered" ? (
        <div aria-live="polite" className="min-w-0">
          {filteredEmpty ?? <Empty title={text.filteredEmpty} />}
        </div>
      ) : state === "empty" ? (
        <div className="min-w-0">{empty ?? <Empty title={text.empty} />}</div>
      ) : view === "grid" ? (
        <FileGrid {...gridProps(shared)} columns={columns} pageRows={gridPageRows} />
      ) : (
        <FileList {...shared} sort={sort} />
      )}
      {state === "ready" && rows.length < pageRows.length && (
        <p
          data-slot="file-browser-capped"
          className="min-h-6 min-w-0 truncate px-1.5 text-xs text-muted-foreground tabular-nums"
        >
          {capped({ shown: formatCount(rows.length), total: formatCount(pageRows.length) })}
        </p>
      )}
      {info && paging && info.pageCount > 1 && state === "ready" && (
        <div
          data-slot="file-browser-pager"
          className="flex min-h-9 min-w-0 flex-wrap items-center gap-2 px-1.5 text-xs text-muted-foreground"
        >
          <span aria-live="polite" className="min-w-0 flex-1 truncate tabular-nums">
            {range({ from: formatCount(info.from), to: formatCount(info.to), total: formatCount(info.total) })}
          </span>
          <IconButton
            size="sm"
            label={text.previousPage}
            disabled={!info.hasPrevious}
            onClick={() => paging.onPageChange(info.page - 1)}
          >
            <ChevronLeft aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
          <IconButton
            size="sm"
            label={text.nextPage}
            disabled={!info.hasNext}
            onClick={() => paging.onPageChange(info.page + 1)}
          >
            <ChevronRight aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
        </div>
      )}
    </div>
  )
}

export { FileBrowser, FileGrid, FileList }
