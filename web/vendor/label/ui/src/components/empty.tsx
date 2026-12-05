import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export interface EmptyProps extends Omit<ComponentProps<"div">, "title"> {
  icon?: ReactNode
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
}

function Empty({ icon, title, description, action, className, children, ...props }: EmptyProps) {
  return (
    <div
      data-slot="empty"
      className={cn(
        "mx-auto grid max-w-sm min-w-0 justify-items-center gap-1.5 px-4 py-10 text-center text-sm text-muted-foreground [overflow-wrap:anywhere]",
        className,
      )}
      {...props}
    >
      {icon && (
        <span data-slot="empty-icon" aria-hidden className="flex [&_svg]:size-5 [&_svg]:shrink-0">
          {icon}
        </span>
      )}
      <p data-slot="empty-title" dir="auto" className="min-w-0 font-semibold text-foreground">
        {title}
      </p>
      {description && (
        <p data-slot="empty-description" dir="auto" className="min-w-0">
          {description}
        </p>
      )}
      {action && (
        <div data-slot="empty-action" className="flex max-w-full flex-wrap justify-center gap-2">
          {action}
        </div>
      )}
      {children}
    </div>
  )
}

export { Empty }
