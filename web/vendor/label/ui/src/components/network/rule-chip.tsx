import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface RuleChipProps extends Omit<ComponentProps<"span">, "children"> {
  label: string
  value: string
  icon?: ReactNode
}

function RuleChip({ label, value, icon, className, ...props }: RuleChipProps) {
  return (
    <span
      data-slot="rule-chip"
      className={cn(
        "inline-flex min-h-6 max-w-full min-w-0 items-center gap-1.25 rounded-full bg-surface-2 px-2 text-xs text-muted-foreground [&_svg]:size-3.5 [&_svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {icon && (
        <span aria-hidden className="contents">
          {icon}
        </span>
      )}
      <span className="shrink-0">{label}</span>
      <b className="min-w-0 truncate font-medium text-foreground" dir="auto" title={value}>
        {value}
      </b>
    </span>
  )
}

export { RuleChip }
