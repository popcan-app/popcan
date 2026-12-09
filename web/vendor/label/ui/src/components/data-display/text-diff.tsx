import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"

export interface TextDiffLabels {
  beforeLabel: string
  afterLabel: string
}

export const textDiffLabels: TextDiffLabels = {
  beforeLabel: "Before:",
  afterLabel: "After:",
}

export interface TextDiffProps extends Omit<ComponentProps<"div">, "children"> {
  before?: string
  after?: string
  labels?: Partial<TextDiffLabels>
}

function TextDiff({ before, after, labels: overrides, className, ...props }: TextDiffProps) {
  const labels = { ...textDiffLabels, ...overrides }
  const hasBefore = before !== undefined && before !== ""
  const hasAfter = after !== undefined && after !== ""
  if (!hasBefore && !hasAfter) return null
  return (
    <div
      data-slot="text-diff"
      className={cn("grid min-w-0 gap-0.5 text-sm leading-normal [overflow-wrap:anywhere]", className)}
      {...props}
    >
      {hasBefore && (
        <del data-slot="text-diff-before" dir="auto" className="min-w-0 text-danger line-through">
          <span className="sr-only">{labels.beforeLabel} </span>
          {before}
        </del>
      )}
      {hasAfter && (
        <ins data-slot="text-diff-after" dir="auto" className="min-w-0 text-ok no-underline">
          <span className="sr-only">{labels.afterLabel} </span>
          {after}
        </ins>
      )}
    </div>
  )
}

export { TextDiff }
