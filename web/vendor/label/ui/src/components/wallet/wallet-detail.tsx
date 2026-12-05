import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface WalletDetailHeaderProps extends Omit<ComponentProps<"div">, "title" | "children"> {
  icon?: ReactNode
  title: string
  subtitle?: ReactNode
  end?: ReactNode
  headingLevel?: 2 | 3
}

function WalletDetailHeader({
  icon,
  title,
  subtitle,
  end,
  headingLevel = 2,
  className,
  ...props
}: WalletDetailHeaderProps) {
  const Heading = headingLevel === 3 ? "h3" : "h2"
  return (
    <div
      data-slot="wallet-detail-header"
      className={cn("flex min-w-0 flex-wrap items-center gap-3", className)}
      {...props}
    >
      {icon}
      <div className="grid min-w-0 flex-1">
        <Heading className="truncate text-xl font-semibold" title={title} dir="auto">
          {title}
        </Heading>
        {subtitle && (
          <div className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {subtitle}
          </div>
        )}
      </div>
      {end}
    </div>
  )
}

export interface WalletDetailFooterProps extends Omit<ComponentProps<"div">, "children"> {
  actions?: ReactNode
  source?: ReactNode
}

function WalletDetailFooter({ actions, source, className, ...props }: WalletDetailFooterProps) {
  if (!actions && !source) return null
  return (
    <div data-slot="wallet-detail-footer" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {actions && <div className="flex min-w-0 flex-wrap items-center gap-2">{actions}</div>}
      {source && (
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {source}
        </div>
      )}
    </div>
  )
}

export { WalletDetailFooter, WalletDetailHeader }
