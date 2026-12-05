import { useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import type { DiffLine } from "../data-display/diff"
import { DiffView } from "../data-display/diff-view"
import { PermissionsDelta, type HeadingLevel, type PermissionsDeltaProps } from "../permissions-delta"

export interface SkillReviewLabels {
  diff: string
  permissions: string
  approve: string
  reject: string
}

export interface SkillReviewProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  title: string
  file: string
  lines: readonly DiffLine[]
  meta?: ReactNode
  description?: ReactNode
  permissions?: Pick<PermissionsDeltaProps, "added" | "removed" | "unchanged" | "labels" | "maxItems">
  onApprove?: () => void
  onReject?: () => void
  approving?: boolean
  approveDisabledReason?: string
  labels?: Partial<SkillReviewLabels>
  maxLines?: number
  headingLevel?: 2 | 3 | 4
}

const headingTags = { 2: "h2", 3: "h3", 4: "h4", 5: "h5", 6: "h6" } as const

export const skillReviewLabels: SkillReviewLabels = {
  diff: "Changes",
  permissions: "Permissions",
  approve: "Apply change",
  reject: "Discard",
}

function SkillReview({
  title,
  file,
  lines,
  meta,
  description,
  permissions,
  onApprove,
  onReject,
  approving = false,
  approveDisabledReason,
  labels: labelOverrides,
  maxLines,
  headingLevel = 3,
  className,
  ...props
}: SkillReviewProps) {
  const level = ([2, 3, 4] as const).includes(headingLevel) ? headingLevel : 3
  const Title = headingTags[level]
  const Section = headingTags[(level + 1) as HeadingLevel]
  const deltaLevel = (level + 2) as HeadingLevel
  const headingId = useId()
  const reasonId = useId()
  const permissionsId = useId()
  const labels = { ...skillReviewLabels, ...labelOverrides }
  const blocked = approveDisabledReason !== undefined
  const fileTitle = useMemo(
    () => (
      <span dir="ltr" className="font-mono" title={file}>
        {file}
      </span>
    ),
    [file],
  )
  return (
    <section
      data-slot="skill-review"
      aria-labelledby={headingId}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      {...props}
    >
      <header data-slot="skill-review-header" className="grid min-w-0 gap-0.5">
        <Title id={headingId} dir="auto" className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
          {title}
        </Title>
        {meta && <div className="min-w-0 text-xs text-muted-foreground">{meta}</div>}
        {description && (
          <div dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {description}
          </div>
        )}
      </header>
      <DiffView label={`${labels.diff}: ${file}`} title={fileTitle} lines={lines} maxHeight="lg" maxLines={maxLines} />
      {permissions && (
        <div data-slot="skill-review-permissions" className="grid min-w-0 gap-1.5">
          <Section id={permissionsId} className="text-xs font-semibold text-muted-foreground">
            {labels.permissions}
          </Section>
          <PermissionsDelta aria-labelledby={permissionsId} headingLevel={deltaLevel} {...permissions} />
        </div>
      )}
      {(onApprove || onReject) && (
        <div data-slot="skill-review-actions" className="flex min-w-0 flex-wrap items-center justify-end gap-2">
          {blocked && (
            <p id={reasonId} className="me-auto min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {approveDisabledReason}
            </p>
          )}
          {onReject && (
            <Button variant="ghost" onClick={onReject} disabled={approving}>
              <span className="truncate">{labels.reject}</span>
            </Button>
          )}
          {onApprove && (
            <Button
              variant="primary"
              onClick={onApprove}
              loading={approving}
              disabled={blocked}
              aria-describedby={blocked ? reasonId : undefined}
            >
              <span className="truncate">{labels.approve}</span>
            </Button>
          )}
        </div>
      )}
    </section>
  )
}

export { SkillReview }
