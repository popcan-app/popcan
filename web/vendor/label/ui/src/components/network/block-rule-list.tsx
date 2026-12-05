import { Ban, Plus, Trash2 } from "lucide-react"
import { useState, type ComponentProps, type FormEvent } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { formatCount } from "../data-display/table"
import { Empty } from "../empty"
import { Field } from "../field"
import { Input } from "../input"
import { checkHostPattern, checkNewRule, defaultRuleErrorText, type RuleErrorCode } from "./rules"
import { sanitizeFlowText } from "./traffic"

export interface BlockRule {
  id: string
  pattern: string
  hits?: number | null
}

export interface BlockRuleListLabels {
  list: string
  pattern: string
  patternHint: string
  add: string
  remove: (pattern: string) => string
  hits: (count: string) => string
  emptyTitle: string
  emptyDescription: string
  more: (count: number) => string
  errors: Record<RuleErrorCode, string>
}

export const defaultBlockRuleListLabels: BlockRuleListLabels = {
  list: "Blocked domains",
  pattern: "Domain",
  patternHint: "example.com or *.example.com",
  add: "Block",
  remove: (pattern) => `Unblock ${pattern}`,
  hits: (count) => `${count} blocked`,
  emptyTitle: "Nothing is blocked",
  emptyDescription: "Domains added here never get an answer",
  more: (count) => (count === 1 ? "1 more domain" : `${count} more domains`),
  errors: defaultRuleErrorText,
}

export interface BlockRuleListProps extends Omit<ComponentProps<"div">, "children"> {
  rules: readonly BlockRule[]
  onAdd: (pattern: string) => void
  onRemove: (id: string) => void
  limit?: number
  maxItems?: number
  disabled?: boolean
  locale?: string
  labels?: Partial<BlockRuleListLabels>
}

function BlockRuleList({
  rules,
  onAdd,
  onRemove,
  limit = 500,
  maxItems = 100,
  disabled = false,
  locale = "en-US",
  labels: labelOverrides,
  className,
  ...props
}: BlockRuleListProps) {
  const labels = { ...defaultBlockRuleListLabels, ...labelOverrides }
  const [draft, setDraft] = useState("")
  const [problem, setProblem] = useState<RuleErrorCode | null>(null)
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const shown = rules.slice(0, cap)
  const hidden = rules.length - shown.length
  const full = rules.length >= limit

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const check = checkNewRule(
      checkHostPattern(draft),
      rules.map((rule) => rule.pattern),
      limit,
    )
    if (!check.ok) {
      setProblem(check.code)
      return
    }
    onAdd(check.value)
    setDraft("")
    setProblem(null)
  }

  return (
    <div data-slot="block-rule-list" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {rules.length === 0 ? (
        <Empty title={labels.emptyTitle} description={labels.emptyDescription} className="py-4" />
      ) : (
        <ul
          aria-label={labels.list}
          className="grid min-w-0 overflow-hidden rounded-lg border border-border bg-surface"
        >
          {shown.map((rule) => {
            const name = sanitizeFlowText(rule.pattern)
            const hits = rule.hits
            return (
              <li
                key={rule.id}
                data-slot="block-rule"
                className="flex min-h-9 min-w-0 items-center gap-2 border-b border-border py-1 ps-3 pe-1 last:border-b-0"
              >
                <Ban aria-hidden className="size-3.5 shrink-0 text-danger" />
                <span className="min-w-0 flex-1 truncate font-mono text-xs" dir="auto" title={name}>
                  {name}
                </span>
                {hits !== undefined && hits !== null && Number.isFinite(hits) && (
                  <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                    {labels.hits(formatCount(hits, locale))}
                  </span>
                )}
                <IconButton
                  size="sm"
                  variant="danger-ghost"
                  label={labels.remove(name)}
                  disabled={disabled}
                  onClick={() => onRemove(rule.id)}
                >
                  <Trash2 aria-hidden />
                </IconButton>
              </li>
            )
          })}
        </ul>
      )}
      {hidden > 0 && <p className="text-xs text-muted-foreground tabular-nums">{labels.more(hidden)}</p>}
      <form
        data-slot="block-rule-form"
        noValidate
        onSubmit={submit}
        className="flex min-w-0 flex-wrap items-start gap-2"
      >
        <Field
          label={labels.pattern}
          error={problem === null ? undefined : labels.errors[problem]}
          disabled={disabled || full}
          className="min-w-40 flex-1"
        >
          <Input
            value={draft}
            onChange={(event) => {
              setDraft(event.currentTarget.value)
              if (problem !== null) setProblem(null)
            }}
            placeholder={labels.patternHint}
            maxLength={260}
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
          />
        </Field>
        <Button type="submit" disabled={disabled || full} className="mt-6.5">
          <Plus aria-hidden />
          {labels.add}
        </Button>
      </form>
      {full && (
        <p data-slot="block-rule-list-full" role="status" className="text-xs text-muted-foreground">
          {labels.errors.limit}
        </p>
      )}
    </div>
  )
}

export { BlockRuleList }
