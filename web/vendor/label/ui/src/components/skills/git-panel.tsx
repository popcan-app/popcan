import { Check, CircleAlert, GitBranch, Upload } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Textarea } from "../textarea"
import { GitStatusMark } from "./git-status-mark"
import { aheadBehindText, keepFirst, type GitFileStatus } from "./skills-format"

export interface GitChange {
  path: string
  status: GitFileStatus
}

export interface GitPanelLabels {
  changes: string
  message: string
  messagePlaceholder: string
  commit: string
  push: string
  noChanges: string
  noMessage: string
  nothingToPush: string
  ahead: (count: number) => string
  behind: (count: number) => string
  upToDate: string
  moreItems: (count: number) => string
}

export const gitPanelLabels: GitPanelLabels = {
  changes: "Changes",
  message: "Commit message",
  messagePlaceholder: "Commit message",
  commit: "Commit",
  push: "Push",
  noChanges: "Nothing to commit",
  noMessage: "Write a commit message to commit",
  nothingToPush: "Nothing to push",
  ahead: (count) => `${count} ahead`,
  behind: (count) => `${count} behind`,
  upToDate: "up to date",
  moreItems: (count) => (count === 1 ? "1 more file" : `${count} more files`),
}

export interface GitPanelProps extends Omit<ComponentProps<"section">, "children"> {
  branch: string
  ahead?: number
  behind?: number
  changes: readonly GitChange[]
  message: string
  onMessageChange: (message: string) => void
  onCommit: () => void
  onPush: () => void
  committing?: boolean
  pushing?: boolean
  disabled?: boolean
  error?: ReactNode
  labels?: Partial<GitPanelLabels>
  syncText?: (ahead: number, behind: number) => string
  statusLabels?: Partial<Record<GitFileStatus, string>>
  onOpenChange?: (path: string) => void
  maxItems?: number
  moreItems?: (count: number) => string
}

function GitPanel({
  branch,
  ahead = 0,
  behind = 0,
  changes,
  message,
  onMessageChange,
  onCommit,
  onPush,
  committing = false,
  pushing = false,
  disabled = false,
  error,
  labels: labelOverrides,
  syncText,
  statusLabels,
  onOpenChange,
  maxItems = 200,
  moreItems,
  className,
  ...props
}: GitPanelProps) {
  const labels = { ...gitPanelLabels, ...labelOverrides }
  const titleId = useId()
  const reasonId = useId()
  const { shown, hidden } = keepFirst(changes, maxItems)
  const commitReason = changes.length === 0 ? labels.noChanges : message.trim() === "" ? labels.noMessage : null
  const pushReason = ahead > 0 ? null : labels.nothingToPush
  const busy = committing || pushing
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  return (
    <section
      data-slot="git-panel"
      aria-labelledby={titleId}
      aria-busy={busy || undefined}
      className={cn("grid min-w-0 gap-2.5", className)}
      {...props}
    >
      <div className="grid min-w-0 gap-1.5">
        <h2 id={titleId} className="mx-1 text-2xs font-semibold text-muted-foreground">
          {labels.changes}
        </h2>
        {changes.length === 0 ? (
          <p className="mx-1 text-sm text-muted-foreground">{labels.noChanges}</p>
        ) : (
          <ul
            aria-label={labels.changes}
            className="grid min-w-0 divide-y divide-border overflow-hidden rounded-lg border border-border bg-surface"
          >
            {shown.map((change) => {
              const content = (
                <>
                  <span
                    dir="auto"
                    className="min-w-0 flex-1 truncate text-start font-mono text-xs text-foreground"
                    title={change.path}
                  >
                    {change.path}
                  </span>
                  <GitStatusMark status={change.status} label={statusLabels?.[change.status]} />
                </>
              )
              const row = "flex min-h-8.5 w-full min-w-0 items-center gap-2.5 px-2.5 py-1"
              return (
                <li key={change.path} data-slot="git-panel-change" data-status={change.status} className="min-w-0">
                  {onOpenChange ? (
                    <button
                      type="button"
                      className={cn(
                        row,
                        "outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring",
                      )}
                      onClick={() => onOpenChange(change.path)}
                    >
                      {content}
                    </button>
                  ) : (
                    <div className={row}>{content}</div>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {hidden > 0 && (
          <p className="text-2xs text-muted-foreground tabular-nums">{(moreItems ?? labels.moreItems)(hidden)}</p>
        )}
      </div>

      <Field label={labels.message} hideLabel disabled={disabled || committing}>
        <Textarea
          data-slot="git-panel-message"
          value={message}
          placeholder={labels.messagePlaceholder}
          maxLength={2000}
          rows={2}
          onChange={(event) => onMessageChange(event.currentTarget.value)}
        />
      </Field>

      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Button
          variant="primary"
          loading={committing}
          disabled={disabled || commitReason !== null || pushing}
          aria-describedby={commitReason && changes.length > 0 ? reasonId : undefined}
          onClick={onCommit}
        >
          {committing ? null : <Check aria-hidden />}
          <span className="truncate">{labels.commit}</span>
        </Button>
        <Button
          loading={pushing}
          disabled={disabled || pushReason !== null || committing}
          title={pushReason ?? undefined}
          onClick={onPush}
        >
          {pushing ? null : <Upload aria-hidden />}
          <span className="truncate">{labels.push}</span>
        </Button>
        <span className="ms-auto flex min-w-0 items-center gap-1 text-2xs text-muted-foreground tabular-nums">
          <GitBranch aria-hidden className="size-3.5 shrink-0" />
          <span dir="auto" className="min-w-0 truncate font-mono" title={branch}>
            {branch}
          </span>
          <span aria-hidden>·</span>
          <span className="shrink-0">
            {syncText ? syncText(ahead, behind) : aheadBehindText(ahead, behind, labels)}
          </span>
        </span>
      </div>
      <div aria-live="polite" className="grid min-w-0 gap-1 empty:sr-only">
        {commitReason && changes.length > 0 && (
          <p id={reasonId} className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {commitReason}
          </p>
        )}
        {hasError && (
          <p
            data-slot="git-panel-error"
            className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
          >
            <CircleAlert aria-hidden />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
    </section>
  )
}

export { GitPanel }
