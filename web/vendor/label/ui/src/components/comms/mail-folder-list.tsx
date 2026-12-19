import { Archive, FileText, Folder, Inbox, Send, ShieldBan, Trash, TriangleExclamationPoint } from "lucide-react"
import type { ReactNode } from "react"
import { cn } from "../../lib/utils"
import { CountBadge } from "../count-badge"
import { SourceList, SourceListGroup, type SourceListProps } from "../source-list"
import { MailAccountDot, type MailAccent } from "./mail-account-dot"

export type MailFolderKind = "inbox" | "sent" | "drafts" | "archive" | "trash" | "spam" | "folder"

const kindIcons: Record<MailFolderKind, ReactNode> = {
  inbox: <Inbox />,
  sent: <Send />,
  drafts: <FileText />,
  archive: <Archive />,
  trash: <Trash />,
  spam: <ShieldBan />,
  folder: <Folder />,
}

const warningIcon = <TriangleExclamationPoint />

export type MailFolderTone = "primary" | "ok" | "warn" | "agent" | "danger" | "neutral"

const toneClasses: Record<MailFolderTone, string> = {
  primary: "bg-primary-soft text-primary",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  agent: "bg-agent-soft text-agent",
  danger: "bg-danger-soft text-danger",
  neutral: "bg-muted text-muted-foreground",
}

export interface MailFolder {
  id: string
  name: string
  kind?: MailFolderKind
  icon?: ReactNode
  tone?: MailFolderTone
  accent?: MailAccent
  description?: string
  unread?: number
  unreadLabel?: string
  count?: number
  countLabel?: string
  error?: string
  disabled?: boolean
}

export interface MailFolderGroup {
  id: string
  label?: string
  folders: readonly MailFolder[]
}

export interface MailFolderListProps extends Omit<SourceListProps, "children" | "onSelect"> {
  groups: readonly MailFolderGroup[]
  selectedId?: string
  onSelect?: (id: string) => void
  maxFolders?: number
  unreadLabel?: (count: number) => string
  countLabel?: (count: number) => string
}

export interface MailFolderListLabels {
  unreadLabel: (count: number) => string
  countLabel: (count: number) => string
}

export const mailFolderListLabels: MailFolderListLabels = {
  unreadLabel: (count) => `${count} unread`,
  countLabel: (count) => (count === 1 ? "1 message" : `${count} messages`),
}

function FolderBadge({ folder, labels }: { folder: MailFolder; labels: MailFolderListLabels }) {
  if (folder.error) {
    return (
      <span
        role="img"
        aria-label={folder.error}
        title={folder.error}
        className="grid min-h-4.5 place-items-center rounded-xs bg-danger-soft px-1.5 text-danger [&_svg]:size-3"
      >
        {warningIcon}
      </span>
    )
  }
  const unread = folder.unread ?? 0
  if (unread > 0) return <CountBadge count={unread} label={folder.unreadLabel ?? labels.unreadLabel(unread)} />
  const count = Math.floor(folder.count ?? 0)
  if (count <= 0) return null
  return (
    <span
      title={folder.countLabel ?? labels.countLabel(count)}
      className="shrink-0 text-2xs text-muted-foreground tabular-nums"
    >
      <span aria-hidden>{count}</span>
      <span className="sr-only">{folder.countLabel ?? labels.countLabel(count)}</span>
    </span>
  )
}

export function capFolders(groups: readonly MailFolderGroup[], max: number): MailFolderGroup[] {
  let budget = Number.isFinite(max) ? Math.max(0, Math.floor(max)) : 0
  return groups.map((group) => {
    const folders = group.folders.slice(0, budget)
    budget -= folders.length
    return { ...group, folders }
  })
}

function FolderLeading({ folder }: { folder: MailFolder }) {
  if (folder.accent) return <MailAccountDot accent={folder.accent} />
  const kind = folder.kind ?? "folder"
  const tone = folder.tone ?? (kind === "inbox" ? "primary" : "neutral")
  return (
    <span
      aria-hidden
      className={cn(
        "grid size-7.5 shrink-0 place-items-center rounded-lg squircle [&_svg]:size-3.5",
        toneClasses[tone],
      )}
    >
      {folder.icon ?? kindIcons[kind]}
    </span>
  )
}

function FolderRow({
  folder,
  selected,
  onSelect,
  labels,
}: {
  folder: MailFolder
  selected: boolean
  onSelect?: (id: string) => void
  labels: MailFolderListLabels
}) {
  const description = folder.error ?? folder.description
  return (
    <li className="min-w-0">
      <button
        type="button"
        data-slot="source-list-item"
        data-folder-kind={folder.kind ?? "folder"}
        aria-current={selected ? "page" : undefined}
        disabled={folder.disabled}
        onClick={onSelect ? () => onSelect(folder.id) : undefined}
        className="flex min-h-11.5 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-start text-sm outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45 aria-[current=page]:bg-selected"
      >
        <FolderLeading folder={folder} />
        <span className="grid min-w-0 flex-1 leading-snug">
          <span dir="auto" title={folder.name} className="min-w-0 truncate font-medium">
            {folder.name}
          </span>
          {description && (
            <span dir="auto" title={description} className="min-w-0 truncate text-2xs text-muted-foreground">
              {description}
            </span>
          )}
        </span>
        <FolderBadge folder={folder} labels={labels} />
      </button>
    </li>
  )
}

function MailFolderList({
  groups,
  selectedId,
  onSelect,
  maxFolders = 200,
  unreadLabel = mailFolderListLabels.unreadLabel,
  countLabel = mailFolderListLabels.countLabel,
  ...props
}: MailFolderListProps) {
  const labels = { unreadLabel, countLabel }
  const shownGroups = capFolders(groups, maxFolders)
  return (
    <SourceList data-slot="mail-folder-list" {...props}>
      {shownGroups.map((group) => (
        <SourceListGroup key={group.id} label={group.label} data-slot="mail-folder-group">
          {group.folders.map((folder) => (
            <FolderRow
              key={folder.id}
              folder={folder}
              selected={folder.id === selectedId}
              onSelect={onSelect}
              labels={labels}
            />
          ))}
        </SourceListGroup>
      ))}
    </SourceList>
  )
}

export { MailFolderList }
