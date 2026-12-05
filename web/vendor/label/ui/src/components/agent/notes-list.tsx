import { Pin, PinOff, RotateCcw, X } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { InlineConfirm } from "../inline-confirm"
import { Tag } from "../tag"
import { capLeading } from "../activity/activity-format"

export interface AgentNote {
  id: string
  text: string
  pinned?: boolean
  cleared?: boolean
  time?: string
  source?: string
}

export function orderNotes<T extends Pick<AgentNote, "pinned" | "cleared">>(notes: readonly T[]): T[] {
  const rank = (note: T) => (note.cleared ? 2 : note.pinned ? 0 : 1)
  return notes.toSorted((a, b) => rank(a) - rank(b))
}

export interface NotesListLabels {
  label: string
  loadMoreLabel: string
  pinLabel: string
  pinnedLabel: string
  clearLabel: string
  restoreLabel: string
  clearedLabel: string
  clearAllLabel: string
  clearAllQuestion: string
  clearAllConfirmLabel: string
}

export const notesListLabels: NotesListLabels = {
  label: "Notes",
  loadMoreLabel: "Load more",
  pinLabel: "Pin",
  pinnedLabel: "Pinned",
  clearLabel: "Clear",
  restoreLabel: "Restore",
  clearedLabel: "Cleared",
  clearAllLabel: "Clear all",
  clearAllQuestion: "Clear every note that is not pinned?",
  clearAllConfirmLabel: "Clear all",
}

export interface NotesListProps extends Omit<ComponentProps<"div">, "children"> {
  notes: readonly AgentNote[]
  label?: string
  onPinChange?: (id: string, pinned: boolean) => void
  onClear?: (id: string) => void
  onRestore?: (id: string) => void
  onClearAll?: () => void
  clearingAll?: boolean
  maxItems?: number
  hasMore?: boolean
  onLoadMore?: () => void
  loadMoreLabel?: string
  pinLabel?: string
  pinnedLabel?: string
  clearLabel?: string
  restoreLabel?: string
  clearedLabel?: string
  clearAllLabel?: string
  clearAllQuestion?: string
  clearAllConfirmLabel?: string
  empty?: ReactNode
}

function NotesList({
  notes,
  label = notesListLabels.label,
  onPinChange,
  onClear,
  onRestore,
  onClearAll,
  clearingAll = false,
  maxItems = 200,
  hasMore = false,
  onLoadMore,
  loadMoreLabel = notesListLabels.loadMoreLabel,
  pinLabel = notesListLabels.pinLabel,
  pinnedLabel = notesListLabels.pinnedLabel,
  clearLabel = notesListLabels.clearLabel,
  restoreLabel = notesListLabels.restoreLabel,
  clearedLabel = notesListLabels.clearedLabel,
  clearAllLabel = notesListLabels.clearAllLabel,
  clearAllQuestion = notesListLabels.clearAllQuestion,
  clearAllConfirmLabel = notesListLabels.clearAllConfirmLabel,
  empty,
  className,
  ...props
}: NotesListProps) {
  const { shown, hidden } = capLeading(orderNotes(notes), maxItems, 200)
  const anyActive = notes.some((note) => !note.cleared && !note.pinned)
  return (
    <div data-slot="notes-list" className={cn("grid min-w-0 gap-1", className)} {...props}>
      {onClearAll && anyActive && (
        <InlineConfirm
          className="justify-self-end"
          label={clearAllLabel}
          question={clearAllQuestion}
          confirmLabel={clearAllConfirmLabel}
          confirming={clearingAll}
          onConfirm={onClearAll}
        />
      )}
      {shown.length === 0 ? (
        empty && <div data-slot="notes-list-empty">{empty}</div>
      ) : (
        <ul aria-label={label} className="grid min-w-0 gap-px">
          {shown.map((note) => (
            <li
              key={note.id}
              data-slot="note"
              data-state={note.cleared ? "cleared" : note.pinned ? "pinned" : "active"}
              className={cn(
                "flex min-w-0 items-start gap-2 rounded-md px-2 py-1.5",
                note.pinned && !note.cleared && "bg-primary-soft/50",
              )}
            >
              {note.pinned && !note.cleared && (
                <span className="mt-0.5 flex shrink-0 text-primary [&_svg]:size-3.5" title={pinnedLabel}>
                  <Pin aria-hidden />
                  <span className="sr-only">{pinnedLabel}</span>
                </span>
              )}
              <div className="grid min-w-0 flex-1 gap-0.5">
                <p
                  dir="auto"
                  className={cn(
                    "min-w-0 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]",
                    note.cleared && "text-muted-foreground line-through",
                  )}
                >
                  {note.text}
                </p>
                {(note.time || note.source || note.cleared) && (
                  <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-2xs text-muted-foreground">
                    {note.cleared && (
                      <Tag size="sm" tone="outline">
                        {clearedLabel}
                      </Tag>
                    )}
                    {note.source && (
                      <span className="min-w-0 truncate" dir="auto" title={note.source}>
                        {note.source}
                      </span>
                    )}
                    {note.time && (
                      <span className="shrink-0 tabular-nums" dir="auto">
                        {note.time}
                      </span>
                    )}
                  </div>
                )}
              </div>
              <span className="flex shrink-0 items-center gap-0.5">
                {note.cleared ? (
                  onRestore && (
                    <Button size="sm" variant="ghost" onClick={() => onRestore(note.id)}>
                      <RotateCcw aria-hidden />
                      <span className="truncate">{restoreLabel}</span>
                    </Button>
                  )
                ) : (
                  <>
                    {onPinChange && (
                      <IconButton
                        data-slot="note-pin"
                        size="sm"
                        label={pinLabel}
                        aria-pressed={Boolean(note.pinned)}
                        onClick={() => onPinChange(note.id, !note.pinned)}
                      >
                        {note.pinned ? <PinOff aria-hidden /> : <Pin aria-hidden />}
                      </IconButton>
                    )}
                    {onClear && (
                      <IconButton
                        data-slot="note-clear"
                        size="sm"
                        variant="danger-ghost"
                        label={clearLabel}
                        onClick={() => onClear(note.id)}
                      >
                        <X aria-hidden />
                      </IconButton>
                    )}
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      {onLoadMore && (hasMore || hidden > 0) && (
        <Button
          data-slot="notes-list-more"
          size="sm"
          variant="ghost"
          onClick={onLoadMore}
          className="justify-self-start"
        >
          {loadMoreLabel}
        </Button>
      )}
    </div>
  )
}

export { NotesList }
