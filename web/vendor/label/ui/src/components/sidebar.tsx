import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"
import { Kbd } from "./kbd"

export type SidebarVariant = "brand" | "quiet"

export interface SidebarProps extends Omit<ComponentProps<"div">, "children"> {
  header?: ReactNode
  dock?: ReactNode
  footer?: ReactNode
  variant?: SidebarVariant
  children: ReactNode
}

function Sidebar({ header, dock, footer, variant = "brand", className, children, ...props }: SidebarProps) {
  const quiet = variant === "quiet"
  return (
    <div
      data-slot="sidebar"
      data-variant={variant}
      className={cn("relative isolate flex min-h-0 flex-1 flex-col overflow-hidden", className)}
      {...props}
    >
      {!quiet && (
        <span
          aria-hidden
          data-slot="sidebar-pattern"
          className="absolute inset-0 -z-10 bg-[radial-gradient(color-mix(in_oklab,var(--color-brand)_26%,transparent)_1px,transparent_1.4px)] bg-size-[9px_9px] [mask-image:radial-gradient(110%_26%_at_100%_0,var(--color-foreground),transparent_70%)] rtl:[mask-image:radial-gradient(110%_26%_at_0_0,var(--color-foreground),transparent_70%)]"
        />
      )}
      {header && (
        <div
          data-slot="sidebar-header"
          className={cn(
            "flex min-w-0 shrink-0 items-center",
            quiet ? "min-h-13 px-3 py-1.5" : "gap-2.5 ps-3.5 pe-2.5 pt-3.5 pb-2",
          )}
        >
          {header}
        </div>
      )}
      <div
        data-slot="sidebar-body"
        className={cn(
          "min-h-30 flex-[1_1_auto] overflow-y-auto px-2 [scrollbar-width:thin]",
          quiet ? "pt-1 pb-3" : "pt-0.5 pb-2",
        )}
      >
        {children}
      </div>
      {dock && (
        <div
          data-slot="sidebar-dock"
          className="relative isolate max-h-[52%] min-h-0 flex-[0_1_auto] overflow-y-auto border-t border-border px-2 pb-2 [scrollbar-width:thin]"
        >
          <span
            aria-hidden
            data-slot="sidebar-dock-pattern"
            className="absolute inset-0 -z-10 min-h-full bg-[radial-gradient(color-mix(in_oklab,var(--color-brand)_30%,transparent)_1.1px,transparent_1.5px)] bg-size-[8px_8px] opacity-80 [mask-image:linear-gradient(transparent,var(--color-foreground)_30%,var(--color-foreground)_70%,transparent)]"
          />
          {dock}
        </div>
      )}
      {footer && (
        <div
          data-slot="sidebar-footer"
          className="flex min-w-0 shrink-0 flex-col gap-px border-t border-border px-2 py-1.5"
        >
          {footer}
        </div>
      )}
    </div>
  )
}

export interface SidebarBrandProps extends Omit<ComponentProps<"div">, "children"> {
  logo: ReactNode
  name: string
  tagline?: string
}

function SidebarBrand({ logo, name, tagline, className, ...props }: SidebarBrandProps) {
  return (
    <div data-slot="sidebar-brand" className={cn("flex min-w-0 flex-1 items-center gap-2.5", className)} {...props}>
      <span
        aria-hidden
        data-slot="sidebar-brand-logo"
        className="grid size-8 shrink-0 place-items-center rounded-lg bg-brand text-brand-foreground shadow-raise [&>svg]:size-4.75"
      >
        {logo}
      </span>
      <span className="grid min-w-0 flex-1 leading-[1.15]">
        <span className="truncate text-md/[1.15] font-semibold tracking-[-0.02em]" dir="auto">
          {name}
        </span>
        {tagline && (
          <span className="truncate text-label/[1.15] text-muted-foreground" dir="auto">
            {tagline}
          </span>
        )}
      </span>
    </div>
  )
}

export interface SidebarButtonProps extends Omit<ComponentProps<"button">, "children"> {
  icon?: ReactNode
  label: string
  shortcut?: string
}

function SidebarButton({ icon, label, shortcut, className, ...props }: SidebarButtonProps) {
  return (
    <button
      type="button"
      data-slot="sidebar-button"
      aria-keyshortcuts={shortcut}
      className={cn(
        "flex min-h-7 w-full min-w-0 items-center gap-2 rounded-md px-2 text-start text-sm text-muted-foreground not-disabled:hover:bg-hover not-disabled:hover:text-foreground disabled:opacity-45 [&>svg]:size-4 [&>svg]:shrink-0",
        className,
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {shortcut && <Kbd aria-hidden>{shortcut}</Kbd>}
    </button>
  )
}

export { Sidebar, SidebarBrand, SidebarButton }
