import { ChevronRight, TriangleAlert } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { pressTarget, type PressTargetProps } from "../../lib/press-target"
import { cn } from "../../lib/utils"

export interface LinkRowListProps extends ComponentProps<"ul"> {
  variant?: "card" | "plain"
}

const listVariants = {
  card: "squircle rounded-xl bg-surface p-1.5 inset-ring inset-ring-border",
  plain: "[&>li]:border-b [&>li]:border-border [&_[data-slot=link-row]]:px-1.5",
} as const

function LinkRowList({ variant = "card", className, ...props }: LinkRowListProps) {
  return (
    <ul
      data-slot="link-row-list"
      data-variant={variant}
      className={cn("grid min-w-0 empty:hidden", listVariants[variant], className)}
      {...props}
    />
  )
}

interface LinkRowOwnProps {
  label: string
  description?: ReactNode
  icon?: ReactNode
  iconTone?: "neutral" | "ok" | "warn" | "danger"
  value?: string
  warning?: string
  action?: string
  as?: "li" | "div"
  className?: string
}

export type LinkRowProps = PressTargetProps<LinkRowOwnProps>

const iconTones = { neutral: "text-muted-foreground", ok: "text-ok", warn: "text-warn", danger: "text-danger" } as const

function LinkRow({
  label,
  description,
  icon,
  iconTone = "neutral",
  value,
  warning,
  action,
  as: Root = "li",
  className,
  ...rest
}: LinkRowProps) {
  return (
    <Root className="min-w-0">
      {pressTarget({
        ...rest,
        "data-slot": "link-row",
        className: cn(
          "flex min-h-13 w-full min-w-0 items-center gap-3 rounded-lg px-3 py-2 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45",
          className,
        ),
        children: (
          <>
            {icon && (
              <span aria-hidden className={cn("flex shrink-0 [&>svg]:size-5", iconTones[iconTone])}>
                {icon}
              </span>
            )}
            <span className="grid min-w-0 flex-1 leading-snug">
              <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
                {label}
              </span>
              {description && (
                <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                  {description}
                </span>
              )}
              {warning && (
                <span
                  data-slot="link-row-warning"
                  className="flex min-w-0 items-start gap-1 text-xs font-medium text-warn"
                >
                  <TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" />
                  <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                    {warning}
                  </span>
                </span>
              )}
            </span>
            {value && (
              <span
                data-slot="link-row-value"
                className="max-w-[45%] shrink-0 truncate text-sm text-muted-foreground"
                dir="auto"
                title={value}
              >
                {value}
              </span>
            )}
            {action ? (
              <span className="max-w-[45%] shrink-0 truncate text-sm font-medium text-primary">{action}</span>
            ) : (
              <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
            )}
          </>
        ),
      })}
    </Root>
  )
}

export { LinkRow, LinkRowList }
