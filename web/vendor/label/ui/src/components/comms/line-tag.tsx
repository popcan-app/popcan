import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { MailAccountDot, type MailAccent } from "./mail-account-dot"

const lineTone: Record<MailAccent, string> = {
  primary: "bg-primary/12 text-primary",
  ok: "bg-ok/12 text-ok",
  warn: "bg-warn/12 text-warn",
  agent: "bg-agent/12 text-agent",
  danger: "bg-danger/12 text-danger",
  brand: "bg-brand/12 text-brand",
}

export interface LineTagProps extends Omit<ComponentProps<"span">, "children"> {
  label: string
  accent?: MailAccent
}

function LineTag({ label, accent = "primary", className, ...props }: LineTagProps) {
  return (
    <span
      data-slot="line-tag"
      className={cn(
        "inline-flex max-w-35 min-w-0 shrink-0 items-center gap-1.25 rounded-full ps-1.25 pe-1.75 text-2xs leading-5 font-medium",
        lineTone[accent],
        className,
      )}
      {...props}
    >
      <MailAccountDot accent={accent} size="sm" />
      <span dir="auto" className="min-w-0 truncate" title={label}>
        {label}
      </span>
    </span>
  )
}

export { LineTag }
