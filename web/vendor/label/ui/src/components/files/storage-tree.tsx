import { ChevronRight, Folder } from "lucide-react"
import { useId, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { useControllable } from "../../lib/use-controllable"
import { Meter } from "../meter"
import { formatSize } from "./file-model"

export interface StorageFolder {
  id: string
  name: string
  system?: boolean
}

export interface StorageRoot {
  id: string
  label: string
  subtitle?: string
  icon?: ReactNode
  tone?: "muted" | "primary"
  used?: number
  total?: number
  folders?: readonly StorageFolder[]
}

export interface StorageSelection {
  rootId: string
  folderId?: string
}

export interface StorageTreeLabels {
  usageText: (used: number, total: number) => string
  moreText: (count: number) => string
  expandLabel: (root: StorageRoot) => string
}

export const storageTreeLabels: StorageTreeLabels = {
  usageText: (used, total) => `${formatSize(used)} of ${formatSize(total)}`,
  moreText: (count) => `${count} more`,
  expandLabel: (root) => `Folders in ${root.label}`,
}

export interface StorageTreeProps extends Omit<ComponentProps<"nav">, "children" | "onSelect"> {
  label: string
  roots: readonly StorageRoot[]
  selected?: StorageSelection | null
  onSelect: (selection: StorageSelection) => void
  expanded?: readonly string[]
  defaultExpanded?: readonly string[]
  onExpandedChange?: (expanded: readonly string[]) => void
  showSystem?: boolean
  maxFolders?: number
  usageText?: (used: number, total: number) => string
  moreText?: (hidden: number) => string
  expandLabel?: (root: StorageRoot) => string
}

const focusable =
  '[data-slot="storage-tree-root"]:not(:disabled), [data-slot="storage-tree-folder"]:not(:disabled), [data-slot="storage-tree-toggle"]:not(:disabled)'

function moveFocus(event: KeyboardEvent<HTMLElement>) {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>(focusable)].filter(
    (item) => item.dataset.slot !== "storage-tree-toggle",
  )
  const active = event.currentTarget.ownerDocument.activeElement
  const index = items.findIndex((item) => item === active)
  if (index === -1) return
  event.preventDefault()
  const last = items.length - 1
  const next =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? last
        : event.key === "ArrowDown"
          ? Math.min(last, index + 1)
          : Math.max(0, index - 1)
  items[next]?.focus()
}

const rowClass =
  "flex w-full min-w-0 items-center gap-2.5 rounded-lg text-start outline-hidden not-disabled:hover:bg-hover aria-[current=page]:bg-selected focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring"

const noRoots: readonly string[] = []

function StorageTree({
  label,
  roots,
  selected,
  onSelect,
  expanded,
  defaultExpanded,
  onExpandedChange,
  showSystem = false,
  maxFolders = 50,
  usageText = storageTreeLabels.usageText,
  moreText = storageTreeLabels.moreText,
  expandLabel = storageTreeLabels.expandLabel,
  className,
  onKeyDown,
  ...props
}: StorageTreeProps) {
  const base = useId()
  const initial = defaultExpanded ?? (selected ? [selected.rootId] : noRoots)
  const [open, setOpen] = useControllable<readonly string[]>(expanded, initial, onExpandedChange)
  const openSet = new Set(open)
  const cap = Number.isFinite(maxFolders) ? Math.max(0, Math.floor(maxFolders)) : 50

  const toggle = (id: string) => {
    setOpen(openSet.has(id) ? open.filter((other) => other !== id) : [...open, id])
  }

  return (
    <nav
      data-slot="storage-tree"
      aria-label={label}
      className={cn("min-w-0", className)}
      onKeyDown={(event) => {
        onKeyDown?.(event)
        if (!event.defaultPrevented) moveFocus(event)
      }}
      {...props}
    >
      <ul className="grid min-w-0 gap-0.5">
        {roots.map((root, rootIndex) => {
          const folders = (root.folders ?? []).filter((folder) => showSystem || !folder.system)
          const shown = folders.slice(0, cap)
          const hidden = folders.length - shown.length
          const isOpen = openSet.has(root.id) && folders.length > 0
          const rootSelected = selected?.rootId === root.id && selected.folderId === undefined
          const hasUsage =
            root.used !== undefined &&
            root.total !== undefined &&
            Number.isFinite(root.used) &&
            Number.isFinite(root.total) &&
            root.total > 0
          const groupId = `${base}-${rootIndex}`
          return (
            <li key={root.id} data-slot="storage-tree-item" className="grid min-w-0 gap-0.5">
              <div className="flex min-w-0 items-center gap-0.5">
                <button
                  type="button"
                  data-slot="storage-tree-root"
                  aria-current={rootSelected ? "page" : undefined}
                  onClick={() => {
                    onSelect({ rootId: root.id })
                    if (!openSet.has(root.id) && folders.length > 0) setOpen([...open, root.id])
                  }}
                  className={cn(rowClass, "min-h-11.5 flex-1 px-2 py-1.5")}
                >
                  {root.icon && (
                    <span
                      aria-hidden
                      data-tone={root.tone ?? "muted"}
                      className={cn(
                        "squircle grid size-7.5 shrink-0 place-items-center rounded-lg [&_svg]:size-3.5",
                        root.tone === "primary" ? "bg-primary-soft text-primary" : "bg-muted text-muted-foreground",
                      )}
                    >
                      {root.icon}
                    </span>
                  )}
                  <span className="grid min-w-0 flex-1 leading-snug">
                    <span className="truncate text-sm font-medium" dir="auto" title={root.label}>
                      {root.label}
                    </span>
                    {root.subtitle && (
                      <span className="truncate text-label text-muted-foreground" dir="auto" title={root.subtitle}>
                        {root.subtitle}
                      </span>
                    )}
                  </span>
                </button>
                {folders.length > 0 && (
                  <button
                    type="button"
                    data-slot="storage-tree-toggle"
                    aria-expanded={isOpen}
                    aria-controls={isOpen ? groupId : undefined}
                    aria-label={expandLabel(root)}
                    title={expandLabel(root)}
                    onClick={() => toggle(root.id)}
                    className="grid size-6 shrink-0 place-items-center rounded-sm text-muted-foreground outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    <ChevronRight
                      aria-hidden
                      className={cn("size-3.5 rtl:-scale-x-100", isOpen && "rotate-90 rtl:-rotate-90")}
                    />
                  </button>
                )}
              </div>
              {isOpen && (
                <ul id={groupId} data-slot="storage-tree-folders" className="grid min-w-0 gap-px ps-5.5">
                  {shown.map((folder) => (
                    <li key={folder.id} className="min-w-0">
                      <button
                        type="button"
                        data-slot="storage-tree-folder"
                        data-system={folder.system || undefined}
                        aria-current={
                          selected?.rootId === root.id && selected.folderId === folder.id ? "page" : undefined
                        }
                        onClick={() => onSelect({ rootId: root.id, folderId: folder.id })}
                        className={cn(
                          rowClass,
                          "min-h-8 gap-2 px-2 text-sm text-muted-foreground aria-[current=page]:text-foreground",
                        )}
                      >
                        <Folder aria-hidden className="size-3.5 shrink-0" />
                        <span className="min-w-0 flex-1 truncate" dir="auto" title={folder.name}>
                          {folder.name}
                        </span>
                      </button>
                    </li>
                  ))}
                  {hidden > 0 && (
                    <li className="min-h-6 truncate px-2 text-2xs text-muted-foreground tabular-nums">
                      {moreText(hidden)}
                    </li>
                  )}
                </ul>
              )}
              {hasUsage && root.used !== undefined && root.total !== undefined && (
                <div
                  data-slot="storage-tree-usage"
                  className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2 ps-12 pe-2 pt-0.5 pb-2.5"
                >
                  <Meter
                    value={root.used}
                    max={root.total}
                    label={`${root.label}: ${usageText(root.used, root.total)}`}
                    valueText={usageText(root.used, root.total)}
                    thresholds={{ warn: 0.8, danger: 0.95 }}
                  />
                  <span className="truncate text-2xs text-muted-foreground tabular-nums">
                    {usageText(root.used, root.total)}
                  </span>
                </div>
              )}
            </li>
          )
        })}
      </ul>
    </nav>
  )
}

export { StorageTree }
