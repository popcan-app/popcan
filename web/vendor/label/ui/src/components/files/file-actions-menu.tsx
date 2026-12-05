import { Copy, Download, FolderInput, FolderOpen, Pencil, Trash2 } from "lucide-react"
import type { ReactNode } from "react"
import { MoreMenu, type MoreMenuItem, type MoreMenuProps } from "../more-menu"

export type FileAction = "open" | "download" | "rename" | "copy" | "move" | "delete"

export const fileActions: readonly FileAction[] = ["open", "download", "rename", "copy", "move", "delete"]

export interface FileActionsMenuLabels {
  open: string
  download: string
  rename: string
  copy: string
  move: string
  delete: string
  trigger: (name: string) => string
}

export const fileActionsMenuLabels: FileActionsMenuLabels = {
  open: "Open",
  download: "Download",
  rename: "Rename",
  copy: "Copy to…",
  move: "Move to…",
  delete: "Delete",
  trigger: (name) => `More for ${name}`,
}

export interface FileActionsMenuProps extends Omit<MoreMenuProps, "label" | "items" | "children" | "onSelect"> {
  entryId: string
  name: string
  actions?: readonly FileAction[]
  disabledActions?: readonly FileAction[]
  onAction: (action: FileAction, entryId: string) => void
  labels?: Partial<FileActionsMenuLabels>
}

const icons: Record<FileAction, ReactNode> = {
  open: <FolderOpen aria-hidden />,
  download: <Download aria-hidden />,
  rename: <Pencil aria-hidden />,
  copy: <Copy aria-hidden />,
  move: <FolderInput aria-hidden />,
  delete: <Trash2 aria-hidden />,
}

const defaultActions: readonly FileAction[] = ["download", "rename", "copy", "move", "delete"]
const noActions: readonly FileAction[] = []

export function fileActionItems(
  entryId: string,
  actions: readonly FileAction[],
  disabled: readonly FileAction[],
  onAction: (action: FileAction, entryId: string) => void,
  labels: FileActionsMenuLabels,
): MoreMenuItem[] {
  const shown = fileActions.filter((action) => actions.includes(action))
  return shown.map((action, index) => ({
    id: action,
    label: labels[action],
    icon: icons[action],
    tone: action === "delete" ? "danger" : "default",
    disabled: disabled.includes(action),
    separated: action === "delete" && index > 0,
    onSelect: () => onAction(action, entryId),
  }))
}

function FileActionsMenu({
  entryId,
  name,
  actions = defaultActions,
  disabledActions = noActions,
  onAction,
  labels,
  ...props
}: FileActionsMenuProps) {
  const text = { ...fileActionsMenuLabels, ...labels }
  const items = fileActionItems(entryId, actions, disabledActions, onAction, text)
  if (items.length === 0) return null
  return <MoreMenu data-slot="file-actions-menu" label={text.trigger(name)} items={items} {...props} />
}

export { FileActionsMenu }
