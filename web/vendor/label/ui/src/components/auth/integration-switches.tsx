import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Field } from "../field"
import { Switch } from "../switch"

export interface IntegrationItem {
  id: string
  label: string
  description?: ReactNode
  icon?: ReactNode
  checked: boolean
  disabled?: boolean
  disabledReason?: ReactNode
  status?: ReactNode
}

export interface IntegrationSwitchesProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  items: readonly IntegrationItem[]
  onCheckedChange: (id: string, checked: boolean) => void
  title?: ReactNode
  pendingIds?: readonly string[]
  maxItems?: number
  empty?: ReactNode
  moreLabel?: (count: number) => string
}

const noIds: readonly string[] = []

export interface IntegrationSwitchesLabels {
  moreLabel: (count: number) => string
}

export const integrationSwitchesLabels: IntegrationSwitchesLabels = {
  moreLabel: (count) => (count === 1 ? "1 more integration" : `${count} more integrations`),
}

function IntegrationSwitches({
  items,
  onCheckedChange,
  title,
  pendingIds = noIds,
  maxItems = 50,
  empty,
  moreLabel = integrationSwitchesLabels.moreLabel,
  className,
  ...props
}: IntegrationSwitchesProps) {
  const titleId = useId()
  const shown = items.slice(0, Math.max(0, maxItems))
  const hidden = items.length - shown.length
  return (
    <section
      data-slot="integration-switches"
      aria-labelledby={title ? titleId : undefined}
      className={cn("grid min-w-0 gap-1.5", className)}
      {...props}
    >
      {title && (
        <h2 id={titleId} className="min-w-0 px-1 text-xs font-semibold text-muted-foreground [overflow-wrap:anywhere]">
          {title}
        </h2>
      )}
      {shown.length === 0 ? (
        empty && (
          <div className="min-w-0 rounded-lg border border-border bg-surface p-3.5 text-sm text-muted-foreground">
            {empty}
          </div>
        )
      ) : (
        <ul className="grid min-w-0 divide-y divide-border overflow-hidden rounded-lg border border-border bg-surface">
          {shown.map((item) => {
            const pending = pendingIds.includes(item.id)
            const description = item.disabled && item.disabledReason ? item.disabledReason : item.description
            return (
              <li
                key={item.id}
                data-slot="integration-switch"
                data-state={item.checked ? "on" : "off"}
                aria-busy={pending || undefined}
                className="flex min-w-0 items-center gap-3 px-3 py-2.5"
              >
                {item.icon && (
                  <span
                    aria-hidden
                    className="grid size-8 shrink-0 place-items-center rounded-lg bg-surface-2 text-muted-foreground [&_svg]:size-4"
                  >
                    {item.icon}
                  </span>
                )}
                <Field layout="row" className="min-w-0 flex-1" label={item.label} description={description}>
                  <span className="flex items-center gap-2">
                    {item.status}
                    <Switch
                      checked={item.checked}
                      disabled={item.disabled || pending}
                      onCheckedChange={(checked) => onCheckedChange(item.id, checked)}
                    />
                  </span>
                </Field>
              </li>
            )
          })}
        </ul>
      )}
      {hidden > 0 && <p className="px-1 text-xs text-muted-foreground tabular-nums">{moreLabel(hidden)}</p>}
    </section>
  )
}

export { IntegrationSwitches }
