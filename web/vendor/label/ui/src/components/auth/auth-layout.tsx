import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface AuthLayoutProps extends Omit<ComponentProps<"div">, "title"> {
  brand?: ReactNode
  title: ReactNode
  description?: ReactNode
  footer?: ReactNode
  footerLabel?: string
  width?: "sm" | "md"
}

const widths = { sm: "max-w-sm", md: "max-w-md" } as const

export interface AuthLayoutLabels {
  footerLabel: string
}

export const authLayoutLabels: AuthLayoutLabels = {
  footerLabel: "More",
}

function AuthLayout({
  brand,
  title,
  description,
  footer,
  footerLabel = authLayoutLabels.footerLabel,
  width = "sm",
  className,
  children,
  ...props
}: AuthLayoutProps) {
  const titleId = useId()
  return (
    <div
      data-slot="auth-layout"
      className={cn("grid min-h-dvh min-w-0 place-items-center bg-background px-4 py-10 text-foreground", className)}
      {...props}
    >
      <div className={cn("grid w-full min-w-0 gap-5", widths[width])}>
        {brand && (
          <div
            data-slot="auth-layout-brand"
            className="flex min-w-0 items-center justify-center gap-2 text-base font-semibold"
          >
            {brand}
          </div>
        )}
        <section
          data-slot="auth-layout-card"
          aria-labelledby={titleId}
          className="grid min-w-0 gap-4 rounded-2xl bg-surface p-6 shadow-card"
        >
          <header className="grid min-w-0 gap-1 text-center [overflow-wrap:anywhere]">
            <h1 id={titleId} className="text-base font-semibold">
              {title}
            </h1>
            {description && <p className="text-sm text-muted-foreground">{description}</p>}
          </header>
          <div data-slot="auth-layout-body" className="grid min-w-0 gap-4">
            {children}
          </div>
        </section>
        {footer && (
          <nav
            data-slot="auth-layout-footer"
            aria-label={footerLabel}
            className="flex min-w-0 flex-wrap items-center justify-center gap-x-4 gap-y-1 text-xs text-muted-foreground"
          >
            {footer}
          </nav>
        )}
      </div>
    </div>
  )
}

export { AuthLayout }
