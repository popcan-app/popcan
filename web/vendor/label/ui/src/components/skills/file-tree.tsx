import { ChevronRight, File, Folder } from "lucide-react"
import { useState, type ComponentProps, type KeyboardEvent, type MouseEvent } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import {
  fileTreeKeyAction,
  fileTreeTabStop,
  fileTreeTypeahead,
  flattenFileTree,
  toggleExpanded,
  type FileTreeNode,
} from "./file-tree-model"
import { GitStatusMark } from "./git-status-mark"
import type { GitFileStatus } from "./skills-format"

const noExpanded: readonly string[] = []

export interface FileTreeProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  nodes: readonly FileTreeNode[]
  expanded?: readonly string[]
  defaultExpanded?: readonly string[]
  onExpandedChange?: (expanded: readonly string[]) => void
  selectedId?: string
  onSelect?: (id: string) => void
  /** A folder is chosen too when it is opened or closed, for what can be done with it */
  selectFolders?: boolean
  statusLabels?: Partial<Record<GitFileStatus, string>>
  maxRows?: number
  moreRows?: (count: number) => string
  countLabel?: (count: number) => string
}

export interface FileTreeLabels {
  moreRows: (count: number) => string
  countLabel: (count: number) => string
}

export const fileTreeLabels: FileTreeLabels = {
  moreRows: (count) => (count === 1 ? "1 more item not shown" : `${count} more items not shown`),
  countLabel: (count) => (count === 1 ? "1 item" : `${count} items`),
}

function focusRow(tree: HTMLElement, id: string) {
  const items = tree.querySelectorAll<HTMLElement>('[data-slot="file-tree-item"]')
  for (const item of items) {
    if (item.dataset.id === id) {
      item.focus()
      return
    }
  }
}

function FileTree({
  label,
  nodes,
  expanded,
  defaultExpanded = noExpanded,
  onExpandedChange,
  selectedId,
  onSelect,
  selectFolders = false,
  statusLabels,
  maxRows = 2000,
  moreRows = fileTreeLabels.moreRows,
  countLabel = fileTreeLabels.countLabel,
  className,
  ...props
}: FileTreeProps) {
  const [open, setOpen] = useControllable<readonly string[]>(expanded, defaultExpanded, onExpandedChange)
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const { rows, hidden } = flattenFileTree(nodes, new Set(open), maxRows)
  const tabStop = fileTreeTabStop(rows, focusedId, selectedId)

  const setFolder = (id: string, next: boolean) => setOpen(toggleExpanded(open, id, next))

  const activate = (node: FileTreeNode) => {
    if (node.kind === "folder") setFolder(node.id, !open.includes(node.id))
    if (node.kind === "file" || selectFolders) onSelect?.(node.id)
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLUListElement>) => {
    if (event.altKey || event.ctrlKey || event.metaKey) return
    const current = (event.target as HTMLElement).closest<HTMLElement>('[data-slot="file-tree-item"]')?.dataset.id
    if (!current) return
    const tree = event.currentTarget
    const action = fileTreeKeyAction(rows, current, event.key)
    if (action) {
      event.preventDefault()
      if (action.type === "focus") {
        setFocusedId(action.id)
        focusRow(tree, action.id)
      } else if (action.type === "expand") {
        setFolder(action.id, true)
      } else if (action.type === "collapse") {
        setFolder(action.id, false)
      } else {
        const row = rows.find((item) => item.node.id === action.id)
        if (row) activate(row.node)
      }
      return
    }
    const match = fileTreeTypeahead(rows, current, event.key)
    if (match) {
      event.preventDefault()
      setFocusedId(match)
      focusRow(tree, match)
    }
  }

  const handleClick = (event: MouseEvent<HTMLLIElement>, node: FileTreeNode) => {
    setFocusedId(node.id)
    if (!event.defaultPrevented) activate(node)
  }

  return (
    <div data-slot="file-tree" className={cn("grid min-w-0 gap-1", className)} {...props}>
      <ul
        data-slot="file-tree-list"
        role="tree"
        aria-label={label}
        className="grid min-w-0 gap-px px-1.5 py-1"
        onKeyDown={handleKeyDown}
      >
        {rows.map((row) => {
          const { node } = row
          const folder = node.kind === "folder"
          const selected = (!folder || selectFolders) && node.id === selectedId
          const childCount = folder ? (node.children?.length ?? 0) : 0
          return (
            <li
              key={node.id}
              data-slot="file-tree-item"
              data-id={node.id}
              data-kind={node.kind}
              role="treeitem"
              aria-level={row.level}
              aria-posinset={row.posinset}
              aria-setsize={row.setsize}
              aria-expanded={folder ? row.expanded : undefined}
              aria-selected={folder && !selectFolders ? undefined : selected}
              tabIndex={node.id === tabStop ? 0 : -1}
              title={node.name}
              style={{
                paddingInlineStart: folder
                  ? `calc(${row.level - 1} * 1.25rem + 0.375rem)`
                  : `max(0.375rem, calc(${row.level - 2} * 1.25rem + 1.75rem))`,
              }}
              className={cn(
                "flex min-h-6.5 min-w-0 items-center gap-1.5 rounded-md pe-1.5 text-sm outline-hidden select-none hover:bg-hover",
                "focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring aria-selected:bg-selected",
                "[&_svg]:size-3.5 [&_svg]:shrink-0",
              )}
              onClick={(event) => handleClick(event, node)}
              onFocus={() => setFocusedId(node.id)}
            >
              {folder && (
                <ChevronRight
                  aria-hidden
                  className={cn("text-muted-foreground rtl:-scale-x-100", row.expanded && "rotate-90 rtl:scale-x-100")}
                />
              )}
              {folder ? (
                <Folder aria-hidden className="text-muted-foreground" />
              ) : (
                <File aria-hidden className="text-muted-foreground" />
              )}
              <span dir="auto" className={cn("min-w-0 flex-1 truncate", folder ? "font-medium" : "font-mono text-xs")}>
                {node.name}
              </span>
              {folder && childCount > 0 && (
                <span className="inline-flex min-h-4.5 shrink-0 items-center rounded-sm bg-muted px-1.5 text-2xs font-medium text-muted-foreground tabular-nums">
                  <span aria-hidden>{childCount}</span>
                  <span className="sr-only">{countLabel(childCount)}</span>
                </span>
              )}
              {node.status && <GitStatusMark status={node.status} label={statusLabels?.[node.status]} />}
            </li>
          )
        })}
      </ul>
      {hidden > 0 && (
        <p data-slot="file-tree-more" className="px-2 text-2xs text-muted-foreground tabular-nums">
          {moreRows(hidden)}
        </p>
      )}
    </div>
  )
}

export { FileTree }
