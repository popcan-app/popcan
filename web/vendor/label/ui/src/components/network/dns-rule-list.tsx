import { ArrowRight, Plus, Trash2 } from "lucide-react"
import { useState, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Empty } from "../empty"
import { Field } from "../field"
import { Input } from "../input"
import { checkHostPattern, checkIpAddress, checkNewRule, defaultRuleErrorText, type RuleErrorCode } from "./rules"
import { sanitizeFlowText } from "./traffic"

export interface DnsRule {
  id: string
  pattern: string
  address: string
}

export interface DnsRuleListLabels {
  list: string
  pattern: string
  patternHint: string
  address: string
  add: string
  remove: (pattern: string) => string
  emptyTitle: string
  emptyDescription: string
  more: (count: number) => string
  errors: Record<RuleErrorCode, string>
  addressErrors: Partial<Record<RuleErrorCode, string>>
}

export const defaultDnsRuleListLabels: DnsRuleListLabels = {
  list: "DNS rules",
  pattern: "Domain",
  patternHint: "example.com or *.example.com",
  address: "Answer with",
  add: "Add",
  remove: (pattern) => `Remove ${pattern}`,
  emptyTitle: "No DNS rules",
  emptyDescription: "Every domain resolves through the chosen resolver",
  more: (count) => (count === 1 ? "1 more rule" : `${count} more rules`),
  errors: defaultRuleErrorText,
  addressErrors: { empty: "Enter an address" },
}

export interface DnsRuleListProps extends Omit<ComponentProps<"div">, "children"> {
  rules: readonly DnsRule[]
  onAdd: (rule: { pattern: string; address: string }) => void
  onRemove: (id: string) => void
  limit?: number
  maxItems?: number
  disabled?: boolean
  labels?: Partial<DnsRuleListLabels>
}

interface Problems {
  pattern?: RuleErrorCode
  address?: RuleErrorCode
}

function DnsRuleList({
  rules,
  onAdd,
  onRemove,
  limit = 500,
  maxItems = 100,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: DnsRuleListProps) {
  const labels = { ...defaultDnsRuleListLabels, ...labelOverrides }
  const [pattern, setPattern] = useState("")
  const [address, setAddress] = useState("")
  const [problems, setProblems] = useState<Problems>({})
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const shown = rules.slice(0, cap)
  const hidden = rules.length - shown.length
  const full = rules.length >= limit

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const patternCheck = checkNewRule(
      checkHostPattern(pattern),
      rules.map((rule) => rule.pattern),
      limit,
    )
    const addressCheck = checkIpAddress(address)
    if (!patternCheck.ok || !addressCheck.ok) {
      setProblems({
        pattern: patternCheck.ok ? undefined : patternCheck.code,
        address: addressCheck.ok ? undefined : addressCheck.code,
      })
      return
    }
    onAdd({ pattern: patternCheck.value, address: addressCheck.value })
    setPattern("")
    setAddress("")
    setProblems({})
  }

  const addressError = (code: RuleErrorCode | undefined): ReactNode =>
    code === undefined ? undefined : (labels.addressErrors[code] ?? labels.errors[code])

  return (
    <div data-slot="dns-rule-list" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {rules.length === 0 ? (
        <Empty title={labels.emptyTitle} description={labels.emptyDescription} className="py-4" />
      ) : (
        <ul
          aria-label={labels.list}
          className="grid min-w-0 overflow-hidden rounded-lg border border-border bg-surface"
        >
          {shown.map((rule) => {
            const name = sanitizeFlowText(rule.pattern)
            const answer = sanitizeFlowText(rule.address)
            return (
              <li
                key={rule.id}
                data-slot="dns-rule"
                className="flex min-h-9 min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 border-b border-border py-1 ps-3 pe-1 last:border-b-0"
              >
                <span className="min-w-0 flex-1 truncate font-mono text-xs" dir="auto" title={name}>
                  {name}
                </span>
                <ArrowRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:rotate-180" />
                <span
                  className="max-w-full min-w-0 truncate font-mono text-xs text-muted-foreground"
                  dir="ltr"
                  title={answer}
                >
                  {answer}
                </span>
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
      <form data-slot="dns-rule-form" noValidate onSubmit={submit} className="flex min-w-0 flex-wrap items-start gap-2">
        <Field
          label={labels.pattern}
          error={problems.pattern === undefined ? undefined : labels.errors[problems.pattern]}
          disabled={disabled || full}
          className="min-w-40 flex-[2_1_12rem]"
        >
          <Input
            value={pattern}
            onChange={(event) => {
              setPattern(event.currentTarget.value)
              if (problems.pattern) setProblems({ ...problems, pattern: undefined })
            }}
            placeholder={labels.patternHint}
            maxLength={260}
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
          />
        </Field>
        <Field
          label={labels.address}
          error={addressError(problems.address)}
          disabled={disabled || full}
          className="min-w-32 flex-[1_1_8rem]"
        >
          <Input
            value={address}
            onChange={(event) => {
              setAddress(event.currentTarget.value)
              if (problems.address) setProblems({ ...problems, address: undefined })
            }}
            maxLength={64}
            autoComplete="off"
            spellCheck={false}
            dir="ltr"
            className="font-mono"
          />
        </Field>
        <Button type="submit" disabled={disabled || full} className="mt-6.5">
          <Plus aria-hidden />
          {labels.add}
        </Button>
      </form>
      {full && (
        <p data-slot="dns-rule-list-full" role="status" className="text-xs text-muted-foreground">
          {labels.errors.limit}
        </p>
      )}
    </div>
  )
}

export { DnsRuleList }
