import { Code } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { RunResultPill, type RunResult } from "./run-list"
import { keepFirst } from "./skills-format"

export interface SkillSummary {
  id: string
  name: string
  folder?: string
  description?: string
  scheduleText?: string
  lastRun?: RunResult
}

export interface SkillListProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  skills: readonly SkillSummary[]
  selectedId?: string
  onSelect?: (id: string) => void
  loading?: boolean
  error?: ReactNode
  onRetry?: () => void
  empty?: ReactNode
  emptyTitle?: string
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  maxItems?: number
  resultLabels?: Partial<Record<RunResult, string>>
}

const codeIcon = <Code />

export interface SkillListLabels {
  emptyTitle: string
  loadMoreLabel: string
}

export const skillListLabels: SkillListLabels = {
  emptyTitle: "No skills yet",
  loadMoreLabel: "Load more",
}

function SkillList({
  label,
  skills,
  selectedId,
  onSelect,
  loading = false,
  error,
  onRetry,
  empty,
  emptyTitle = skillListLabels.emptyTitle,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel = skillListLabels.loadMoreLabel,
  maxItems = 500,
  resultLabels,
  className,
  ...props
}: SkillListProps) {
  const { shown } = keepFirst(skills, maxItems)
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const frame = cn("grid min-w-0 gap-1", className)

  if (loading) {
    return (
      <div data-slot="skill-list" aria-busy className={frame} {...props}>
        <Skeleton className="h-11" />
        <Skeleton className="h-11" />
        <Skeleton className="h-11" />
      </div>
    )
  }
  if (hasError) {
    return (
      <div data-slot="skill-list" className={frame} {...props}>
        <LoadError description={error} onRetry={onRetry} />
      </div>
    )
  }
  return (
    <div data-slot="skill-list" className={frame} {...props}>
      {shown.length === 0 ? (
        (empty ?? <Empty icon={codeIcon} title={emptyTitle} />)
      ) : (
        <ul aria-label={label} className="grid min-w-0 gap-px">
          {shown.map((skill) => {
            const selected = skill.id === selectedId
            const meta = [skill.folder, skill.scheduleText].filter(Boolean).join(" · ")
            const content = (
              <>
                <span className="grid min-w-0 flex-1">
                  <span dir="auto" className="truncate text-sm font-medium" title={skill.name}>
                    {skill.name}
                  </span>
                  {(meta || skill.description) && (
                    <span
                      dir="auto"
                      className="truncate text-xs text-muted-foreground"
                      title={meta || skill.description}
                    >
                      {meta || skill.description}
                    </span>
                  )}
                </span>
                {skill.lastRun && <RunResultPill result={skill.lastRun} label={resultLabels?.[skill.lastRun]} />}
              </>
            )
            const row = "flex min-h-11 w-full min-w-0 items-center gap-2 rounded-lg px-2.5 py-1.5 text-start"
            return (
              <li key={skill.id} data-slot="skill-list-item" className="min-w-0">
                {onSelect ? (
                  <button
                    type="button"
                    aria-current={selected || undefined}
                    className={cn(
                      row,
                      "outline-hidden not-disabled:hover:bg-hover aria-[current=true]:bg-selected focus-visible:outline-2 focus-visible:outline-ring",
                    )}
                    onClick={() => onSelect(skill.id)}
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
      {hasMore && onLoadMore && shown.length < maxItems && (
        <Button variant="ghost" size="sm" loading={loadingMore} className="justify-self-start" onClick={onLoadMore}>
          {loadMoreLabel}
        </Button>
      )}
    </div>
  )
}

export { SkillList }
