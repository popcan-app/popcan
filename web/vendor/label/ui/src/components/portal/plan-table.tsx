import { ArrowUpRight } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { previewText } from "../comms/comms-format"
import { Tag } from "../tag"
import { linkTarget, safeHref } from "./portal-format"

export interface HostingPlan {
  id: string
  name: string
  cpu: string
  memory: string
  disk: string
  region: string
  price: string
  href?: string
  featured?: boolean
}

export interface PlanTableLabels {
  plan: string
  cpu: string
  memory: string
  disk: string
  region: string
  price: string
  order: string
  orderPlan: (plan: string) => string
  featured: string
  empty: string
  unavailable: string
}

export const defaultPlanTableLabels: PlanTableLabels = {
  plan: "Plan",
  cpu: "CPU",
  memory: "Memory",
  disk: "Disk",
  region: "Region",
  price: "Per month",
  order: "Order",
  orderPlan: (plan) => `Order ${plan}`,
  featured: "Fits Popcan best",
  empty: "No plans listed",
  unavailable: "This plan cannot be ordered from here",
}

export interface PlanTableProps extends Omit<ComponentProps<"div">, "children"> {
  caption: string
  plans: readonly HostingPlan[]
  disabled?: boolean
  disabledReason?: string
  maxPlans?: number
  labels?: Partial<PlanTableLabels>
}

const cell = "px-2 py-1.5 align-middle"
const head = "px-2 py-1 text-start text-2xs font-semibold whitespace-nowrap text-muted-foreground"

function PlanTable({
  caption,
  plans,
  disabled = false,
  disabledReason,
  maxPlans = 50,
  labels: labelOverrides,
  className,
  ...props
}: PlanTableProps) {
  const labels = { ...defaultPlanTableLabels, ...labelOverrides }
  const shown = plans.slice(0, Math.max(0, Math.floor(Number.isFinite(maxPlans) ? maxPlans : 50)))
  const reasonId = useId()
  const unavailableId = useId()
  const blockedBy = disabled && disabledReason ? reasonId : disabled ? undefined : unavailableId
  const anyUnavailable = !disabled && shown.some((plan) => safeHref(plan.href) === undefined)
  return (
    <div
      data-slot="plan-table"
      data-disabled={disabled || undefined}
      className={cn("min-w-0 overflow-x-auto rounded-lg border border-border", className)}
      {...props}
    >
      {shown.length === 0 ? (
        <p className="px-3 py-2.5 text-xs text-muted-foreground">{labels.empty}</p>
      ) : (
        <table className="w-full min-w-120 border-collapse text-xs">
          <caption className="sr-only">{caption}</caption>
          <thead className="border-b border-border bg-surface-2">
            <tr>
              <th scope="col" className={head}>
                {labels.plan}
              </th>
              <th scope="col" className={head}>
                {labels.cpu}
              </th>
              <th scope="col" className={head}>
                {labels.memory}
              </th>
              <th scope="col" className={head}>
                {labels.disk}
              </th>
              <th scope="col" className={head}>
                {labels.region}
              </th>
              <th scope="col" className={cn(head, "text-end")}>
                {labels.price}
              </th>
              <th scope="col" className={head}>
                <span className="sr-only">{labels.order}</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {shown.map((plan) => {
              const name = previewText(plan.name, 80)
              const href = disabled ? undefined : safeHref(plan.href)
              return (
                <tr key={plan.id} data-slot="plan-table-row" data-featured={plan.featured || undefined}>
                  <th scope="row" className={cn(cell, "text-start font-medium")}>
                    <span className="flex max-w-44 min-w-0 flex-wrap items-center gap-1">
                      <span className="min-w-0 truncate" dir="auto" title={name}>
                        {name}
                      </span>
                      {plan.featured && (
                        <Tag size="sm" tone="primary">
                          {labels.featured}
                        </Tag>
                      )}
                    </span>
                  </th>
                  <td className={cn(cell, "whitespace-nowrap tabular-nums")}>{plan.cpu}</td>
                  <td className={cn(cell, "whitespace-nowrap tabular-nums")}>{plan.memory}</td>
                  <td className={cn(cell, "whitespace-nowrap tabular-nums")}>{plan.disk}</td>
                  <td className={cell}>
                    <span className="block max-w-32 truncate" dir="auto" title={plan.region}>
                      {plan.region}
                    </span>
                  </td>
                  <td className={cn(cell, "text-end font-semibold whitespace-nowrap tabular-nums")}>{plan.price}</td>
                  <td className={cn(cell, "text-end")}>
                    {href ? (
                      <Button asChild size="sm" variant="flat">
                        <a href={href} {...linkTarget(href)} aria-label={labels.orderPlan(name)}>
                          {labels.order}
                          <ArrowUpRight aria-hidden className="rtl:-scale-x-100" />
                        </a>
                      </Button>
                    ) : (
                      <Button
                        size="sm"
                        variant="flat"
                        disabled
                        aria-label={labels.orderPlan(name)}
                        aria-describedby={blockedBy}
                      >
                        {labels.order}
                      </Button>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
      {disabled && disabledReason && (
        <p
          id={reasonId}
          data-slot="plan-table-reason"
          dir="auto"
          className="border-t border-border px-3 py-2 text-xs text-muted-foreground [overflow-wrap:anywhere]"
        >
          {disabledReason}
        </p>
      )}
      {anyUnavailable && (
        <span id={unavailableId} className="sr-only">
          {labels.unavailable}
        </span>
      )}
    </div>
  )
}

export { PlanTable }
