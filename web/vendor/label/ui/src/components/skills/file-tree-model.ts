import type { GitFileStatus } from "./skills-format"

export interface FileTreeNode {
  id: string
  name: string
  kind: "folder" | "file"
  status?: GitFileStatus
  children?: readonly FileTreeNode[]
}

export interface FileTreeRow {
  node: FileTreeNode
  level: number
  parentId: string | null
  posinset: number
  setsize: number
  expanded: boolean
}

export interface FlatFileTree {
  rows: FileTreeRow[]
  hidden: number
}

export const fileTreeMaxDepth = 32

function wholeCap(value: number, fallback: number): number {
  if (!Number.isFinite(value)) return fallback
  return Math.max(0, Math.floor(value))
}

export function flattenFileTree(
  nodes: readonly FileTreeNode[],
  expanded: ReadonlySet<string>,
  maxRows = 2000,
): FlatFileTree {
  const cap = wholeCap(maxRows, 2000)
  const rows: FileTreeRow[] = []
  let hidden = 0
  const seen = new Set<string>()
  const walk = (list: readonly FileTreeNode[], level: number, parentId: string | null) => {
    list.forEach((node, index) => {
      if (seen.has(node.id)) return
      seen.add(node.id)
      const open = node.kind === "folder" && expanded.has(node.id)
      if (rows.length < cap) {
        rows.push({ node, level, parentId, posinset: index + 1, setsize: list.length, expanded: open })
      } else {
        hidden += 1
      }
      if (open && node.children && level < fileTreeMaxDepth) walk(node.children, level + 1, node.id)
    })
  }
  walk(nodes, 1, null)
  return { rows, hidden }
}

export type FileTreeAction =
  | { type: "focus"; id: string }
  | { type: "expand"; id: string }
  | { type: "collapse"; id: string }
  | { type: "activate"; id: string }

export function fileTreeKeyAction(rows: readonly FileTreeRow[], currentId: string, key: string): FileTreeAction | null {
  const index = rows.findIndex((row) => row.node.id === currentId)
  const row = rows[index]
  if (!row) return null
  const focusAt = (at: number): FileTreeAction | null => {
    const target = rows[at]
    return target && target.node.id !== currentId ? { type: "focus", id: target.node.id } : null
  }
  switch (key) {
    case "ArrowDown":
      return focusAt(index + 1)
    case "ArrowUp":
      return focusAt(index - 1)
    case "Home":
      return focusAt(0)
    case "End":
      return focusAt(rows.length - 1)
    case "ArrowRight":
      if (row.node.kind !== "folder") return null
      if (!row.expanded) return { type: "expand", id: row.node.id }
      return rows[index + 1]?.parentId === row.node.id ? focusAt(index + 1) : null
    case "ArrowLeft":
      if (row.node.kind === "folder" && row.expanded) return { type: "collapse", id: row.node.id }
      return row.parentId === null ? null : { type: "focus", id: row.parentId }
    case "Enter":
    case " ":
      return { type: "activate", id: row.node.id }
    default:
      return null
  }
}

export function fileTreeTypeahead(rows: readonly FileTreeRow[], currentId: string, char: string): string | null {
  if (char.length !== 1 || char.trim() === "") return null
  const wanted = char.toLowerCase()
  const start = rows.findIndex((row) => row.node.id === currentId)
  for (let step = 1; step <= rows.length; step += 1) {
    const row = rows[(start + step + rows.length) % rows.length]
    if (row && row.node.name.toLowerCase().startsWith(wanted)) return row.node.id
  }
  return null
}

export function toggleExpanded(expanded: readonly string[], id: string, open: boolean): string[] {
  const without = expanded.filter((item) => item !== id)
  return open ? [...without, id] : without
}

export function fileTreeTabStop(rows: readonly FileTreeRow[], focusedId: string | null, selectedId?: string) {
  const has = (id: string | null | undefined) => id != null && rows.some((row) => row.node.id === id)
  if (has(focusedId)) return focusedId
  if (has(selectedId)) return selectedId ?? null
  return rows[0]?.node.id ?? null
}
