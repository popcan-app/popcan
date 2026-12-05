import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"

export const mailAccents = ["primary", "ok", "warn", "agent", "danger", "brand"] as const

export type MailAccent = (typeof mailAccents)[number]

const accents: Record<MailAccent, string> = {
  primary: "bg-primary ring-primary/22",
  ok: "bg-ok ring-ok/22",
  warn: "bg-warn ring-warn/22",
  agent: "bg-agent ring-agent/22",
  danger: "bg-danger ring-danger/22",
  brand: "bg-brand ring-brand/22",
}

const sizes = {
  sm: "size-1.5",
  md: "size-2.5 ring-[2.5px]",
} as const

export interface MailAccountDotProps extends Omit<ComponentProps<"span">, "children"> {
  accent?: MailAccent
  size?: keyof typeof sizes
  faded?: boolean
  label?: string
}

function MailAccountDot({
  accent = "primary",
  size = "md",
  faded = false,
  label,
  className,
  ...props
}: MailAccountDotProps) {
  return (
    <span
      data-slot="mail-account-dot"
      data-accent={accent}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn(
        "inline-block shrink-0 rounded-full",
        accents[accent],
        sizes[size],
        faded && "opacity-35",
        className,
      )}
      {...props}
    />
  )
}

export { MailAccountDot }
