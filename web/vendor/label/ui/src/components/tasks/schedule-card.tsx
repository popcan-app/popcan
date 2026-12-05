import { Check, Pause, Play, Trash2 } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { KeyValueGrid, type KeyValueGridItem } from "../data-display/key-value-grid"
import { InlineConfirm } from "../inline-confirm"
import { Tag } from "../tag"
import { TaskKindIcon, type TaskKind } from "./task-kind"

export type ScheduleState = "pending" | "active" | "paused"

export type ScheduleAction = "approve" | "pause" | "resume" | "delete"

export interface ScheduleCardLabels {
  states: Record<ScheduleState, string>
  approve: string
  pause: string
  resume: string
  delete: string
  deleteQuestion: string
  deleteConfirm: string
  cancel: string
}

export const defaultScheduleCardLabels: ScheduleCardLabels = {
  states: { pending: "Needs approval", active: "Active", paused: "Paused" },
  approve: "Approve",
  pause: "Pause",
  resume: "Resume",
  delete: "Delete",
  deleteQuestion: "Delete this schedule?",
  deleteConfirm: "Delete",
  cancel: "Cancel",
}

const deleteIcon = <Trash2 aria-hidden />

const stateTones = { pending: "warn", active: "ok", paused: "neutral" } as const

export interface ScheduleCardProps extends Omit<ComponentProps<"article">, "title"> {
  title: string
  summary?: string
  kind?: TaskKind
  state: ScheduleState
  fields?: readonly KeyValueGridItem[]
  note?: ReactNode
  busy?: ScheduleAction | null
  disabled?: boolean
  onApprove?: () => void
  onPause?: () => void
  onResume?: () => void
  onDelete?: () => void
  labels?: Partial<ScheduleCardLabels>
}

function ScheduleCard({
  title,
  summary,
  kind,
  state,
  fields,
  note,
  busy = null,
  disabled = false,
  onApprove,
  onPause,
  onResume,
  onDelete,
  labels,
  className,
  ...props
}: ScheduleCardProps) {
  const titleId = useId()
  const text = { ...defaultScheduleCardLabels, ...labels }
  const states = { ...defaultScheduleCardLabels.states, ...labels?.states }
  const inactive = disabled || busy !== null
  return (
    <article
      data-slot="schedule-card"
      data-state={state}
      aria-labelledby={titleId}
      aria-busy={busy !== null || undefined}
      className={cn("grid min-w-0 gap-3 rounded-xl bg-surface p-3 shadow-card", className)}
      {...props}
    >
      <header className="flex min-w-0 items-start gap-2.5">
        {kind && <TaskKindIcon kind={kind} />}
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h3 id={titleId} className="truncate text-sm font-medium" title={title} dir="auto">
            {title}
          </h3>
          {summary && (
            <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
              {summary}
            </p>
          )}
        </div>
        <Tag data-slot="schedule-card-state" tone={stateTones[state]} size="sm" className="shrink-0">
          {states[state]}
        </Tag>
      </header>
      {fields && fields.length > 0 && <KeyValueGrid items={fields} size="sm" />}
      {note && <div className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{note}</div>}
      <footer data-slot="schedule-card-actions" className="flex min-w-0 flex-wrap items-center gap-1.5">
        {state === "pending" && onApprove && (
          <Button size="sm" variant="primary" loading={busy === "approve"} disabled={inactive} onClick={onApprove}>
            {busy !== "approve" && <Check aria-hidden />}
            <span className="truncate">{text.approve}</span>
          </Button>
        )}
        {state === "active" && onPause && (
          <Button size="sm" loading={busy === "pause"} disabled={inactive} onClick={onPause}>
            {busy !== "pause" && <Pause aria-hidden />}
            <span className="truncate">{text.pause}</span>
          </Button>
        )}
        {state === "paused" && onResume && (
          <Button size="sm" loading={busy === "resume"} disabled={inactive} onClick={onResume}>
            {busy !== "resume" && <Play aria-hidden />}
            <span className="truncate">{text.resume}</span>
          </Button>
        )}
        {onDelete && (
          <InlineConfirm
            className="ms-auto"
            label={text.delete}
            icon={deleteIcon}
            question={text.deleteQuestion}
            confirmLabel={text.deleteConfirm}
            cancelLabel={text.cancel}
            confirming={busy === "delete"}
            disabled={disabled || (busy !== null && busy !== "delete")}
            onConfirm={onDelete}
          />
        )}
      </footer>
    </article>
  )
}

export { ScheduleCard }
