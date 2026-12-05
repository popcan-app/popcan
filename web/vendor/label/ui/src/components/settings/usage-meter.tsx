import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Meter, ratioOf, toneFor, type MeterTone } from "../meter"
import { formatMoney, type CurrencyFormat } from "./settings"

export interface UsageMeterText {
  of: (spent: string, budget: string) => string
  noBudget: (spent: string) => string
  percent: (value: number) => string
  over: string
}

export const defaultUsageMeterText: UsageMeterText = {
  of: (spent, budget) => `${spent} of ${budget}`,
  noBudget: (spent) => `${spent} spent · no limit`,
  percent: (value) => `${value}%`,
  over: "Limit reached",
}

export interface UsageMeterProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  spent: number
  budget?: number | null
  money?: CurrencyFormat
  note?: ReactNode
  tone?: MeterTone
  thresholds?: { warn?: number; danger?: number }
  text?: Partial<UsageMeterText>
}

const defaultThresholds = { warn: 0.8, danger: 1 }

function UsageMeter({
  label,
  spent,
  budget = null,
  money,
  note,
  tone = "agent",
  thresholds = defaultThresholds,
  text: overrides,
  className,
  ...props
}: UsageMeterProps) {
  const text = { ...defaultUsageMeterText, ...overrides }
  const labelId = useId()
  const spentText = formatMoney(spent, money)
  const limited = budget !== null && Number.isFinite(budget) && budget > 0
  const ratio = limited ? ratioOf(spent, budget) : 0
  const over = limited && Number.isFinite(spent) && spent >= budget
  const percent = limited
    ? Math.min(999, Math.max(0, Math.round(((Number.isFinite(spent) ? spent : 0) / budget) * 100)))
    : 0
  const valueText = limited ? text.of(spentText, formatMoney(budget, money)) : text.noBudget(spentText)
  const shownTone = limited ? toneFor(ratio, tone, thresholds) : tone

  return (
    <div
      data-slot="usage-meter"
      data-tone={shownTone}
      data-over={over || undefined}
      role="group"
      aria-labelledby={labelId}
      className={cn("grid min-w-0 gap-1.5", className)}
      {...props}
    >
      <div className="flex min-w-0 items-baseline gap-2">
        <span id={labelId} className="min-w-0 flex-1 truncate text-sm font-medium" title={label} dir="auto">
          {label}
        </span>
        {limited && <span className="shrink-0 text-sm tabular-nums">{text.percent(percent)}</span>}
      </div>
      {limited && <Meter label={label} value={ratio} max={1} tone={shownTone} valueText={valueText} />}
      <p className="flex min-w-0 flex-wrap gap-x-1.5 text-xs text-muted-foreground tabular-nums">
        <span className="min-w-0">{valueText}</span>
        {over && (
          <>
            <span aria-hidden>·</span>
            <span className="font-medium text-danger">{text.over}</span>
          </>
        )}
        {note && (
          <>
            <span aria-hidden>·</span>
            <span className="min-w-0 [overflow-wrap:anywhere]">{note}</span>
          </>
        )}
      </p>
    </div>
  )
}

export { UsageMeter }
