import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export type CalloutTone = "info" | "warn" | "danger" | "success" | "agent" | "neutral"

export type CalloutTitleStyle = "text" | "mono" | "code"

export type CalloutVariant = "card" | "bar"

const boxTones: Record<CalloutTone, string> = {
  info: "bg-[color-mix(in_oklab,var(--color-primary)_8%,var(--color-surface))] inset-ring-primary/22",
  warn: "bg-[color-mix(in_oklab,var(--color-warn)_8%,var(--color-surface))] inset-ring-warn/22",
  danger: "bg-[color-mix(in_oklab,var(--color-danger)_8%,var(--color-surface))] inset-ring-danger/22",
  success: "bg-[color-mix(in_oklab,var(--color-ok)_8%,var(--color-surface))] inset-ring-ok/22",
  agent: "bg-[color-mix(in_oklab,var(--color-agent)_8%,var(--color-surface))] inset-ring-agent/22",
  neutral: "bg-surface-2 inset-ring-border",
}

const barTones: Record<CalloutTone, string> = {
  info: "border-primary/22",
  warn: "border-warn/22",
  danger: "border-danger/22",
  success: "border-ok/22",
  agent: "border-agent/22",
  neutral: "border-border",
}

const iconTones: Record<CalloutTone, string> = {
  info: "bg-primary/16 text-primary",
  warn: "bg-warn/16 text-warn",
  danger: "bg-danger/16 text-danger",
  success: "bg-ok/16 text-ok",
  agent: "bg-agent/16 text-agent",
  neutral: "bg-surface text-muted-foreground",
}

const titleStyles: Record<CalloutTitleStyle, string> = {
  text: "text-sm",
  mono: "font-mono text-sm tabular-nums",
  code: "font-mono text-xl tracking-wider tabular-nums",
}

export interface CalloutProps extends Omit<ComponentProps<"div">, "title"> {
  tone?: CalloutTone
  icon?: ReactNode
  title?: ReactNode
  titleStyle?: CalloutTitleStyle
  actions?: ReactNode
  variant?: CalloutVariant
}

function Callout({
  tone = "info",
  icon,
  title,
  titleStyle = "text",
  actions,
  variant = "card",
  role = "note",
  className,
  children,
  ...props
}: CalloutProps) {
  return (
    <div
      data-slot="callout"
      data-tone={tone}
      data-variant={variant}
      role={role}
      className={cn(
        "flex min-w-0 flex-wrap items-start gap-3",
        boxTones[tone],
        variant === "card" ? "squircle rounded-2xl px-3.5 py-3 inset-ring" : "items-center border-b px-5 py-2.5",
        variant === "bar" && barTones[tone],
        className,
      )}
      {...props}
    >
      {icon && (
        <span
          data-slot="callout-icon"
          aria-hidden
          className={cn(
            "squircle grid size-8 shrink-0 place-items-center rounded-lg [&_svg]:size-4",
            iconTones[tone],
            variant === "bar" && "size-5 bg-transparent",
          )}
        >
          {icon}
        </span>
      )}
      <div
        data-slot="callout-body"
        className={cn(
          "min-w-0 flex-1 basis-44 leading-snug",
          variant === "card" ? "grid gap-0.5 pt-px" : "flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5",
        )}
      >
        {title && (
          <div
            data-slot="callout-title"
            dir="auto"
            className={cn("min-w-0 font-semibold [overflow-wrap:anywhere]", titleStyles[titleStyle])}
          >
            {title}
          </div>
        )}
        {children && (
          <div
            data-slot="callout-description"
            dir="auto"
            className={cn(
              "min-w-0 text-foreground/80 [overflow-wrap:anywhere]",
              variant === "card" ? "text-xs" : "text-sm",
            )}
          >
            {children}
          </div>
        )}
      </div>
      {actions && (
        <div data-slot="callout-actions" className="flex max-w-full min-w-0 flex-wrap items-center gap-1.5 self-center">
          {actions}
        </div>
      )}
    </div>
  )
}

export { Callout }
