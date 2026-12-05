import { Check } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Meter, ratioOf } from "../meter"

export interface GoalMeterProps extends Omit<ComponentProps<"section">, "children"> {
  title: string
  current: number
  goal: number
  format: (value: number) => string
  valueText?: (current: string, goal: string) => string
  meta?: string
  reachedText?: string
}

export interface GoalMeterLabels {
  valueText: (current: string, goal: string) => string
}

export const goalMeterLabels: GoalMeterLabels = {
  valueText: (current, goal) => `${current} of ${goal}`,
}

function GoalMeter({
  title,
  current,
  goal,
  format,
  valueText = goalMeterLabels.valueText,
  meta,
  reachedText,
  className,
  ...props
}: GoalMeterProps) {
  const titleId = useId()
  const safeCurrent = Number.isFinite(current) ? Math.max(0, current) : 0
  const safeGoal = Number.isFinite(goal) ? Math.max(0, goal) : 0
  const reached = safeGoal > 0 && safeCurrent >= safeGoal
  const ratio = ratioOf(safeCurrent, safeGoal)
  const amounts = valueText(format(safeCurrent), format(safeGoal))
  const percent = `${Math.floor(ratio * 100)}%`
  return (
    <section
      data-slot="goal-meter"
      data-state={reached ? "reached" : "open"}
      aria-labelledby={titleId}
      className={cn("squircle grid min-w-0 rounded-xl bg-surface p-3 inset-ring inset-ring-border", className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
        <h3 id={titleId} dir="auto" title={title} className="min-w-0 truncate text-sm font-bold">
          {title}
        </h3>
        <span data-slot="goal-meter-value" className="text-sm tabular-nums">
          {amounts}
        </span>
      </div>
      <Meter
        value={safeCurrent}
        max={safeGoal}
        label={title}
        valueText={`${amounts} (${percent})`}
        tone="ok"
        className="mt-2 mb-1 h-1.5"
      />
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-0.5 text-sm text-muted-foreground">
        {meta && (
          <span dir="auto" className="min-w-0 [overflow-wrap:anywhere] tabular-nums">
            {meta}
          </span>
        )}
        {reached && reachedText ? (
          <span data-slot="goal-meter-reached" className="flex min-w-0 items-center gap-1 text-ok [&_svg]:size-3.5">
            <Check aria-hidden />
            <span className="min-w-0 truncate">{reachedText}</span>
          </span>
        ) : (
          !meta && <span className="tabular-nums">{percent}</span>
        )}
      </div>
    </section>
  )
}

export { GoalMeter }
