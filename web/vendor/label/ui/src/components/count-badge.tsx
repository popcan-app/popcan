import type { ComponentProps } from "react"
import { cn } from "../lib/utils"

const tones = {
  brand: "bg-brand/14 text-foreground",
  "agent-soft": "bg-agent-soft text-agent",
  primary: "bg-primary text-primary-foreground",
  danger: "bg-danger text-danger-foreground",
  agent: "bg-agent text-agent-foreground",
  neutral: "bg-muted text-muted-foreground",
} as const

export interface CountBadgeProps extends Omit<ComponentProps<"span">, "children"> {
  count: number
  label: string
  text?: string
  max?: number
  tone?: keyof typeof tones
}

function formatCount(count: number, max: number): string | null {
  if (!Number.isFinite(count) || count <= 0) return null
  const whole = Math.floor(count)
  return whole > max ? `${max}+` : String(whole)
}

function CountBadge({ count, label, text, max = 99, tone = "primary", className, ...props }: CountBadgeProps) {
  const shown = text || formatCount(count, max)
  if (!shown) return null
  return (
    <span
      data-slot="count-badge"
      title={label}
      className={cn(
        "inline-flex min-h-4 min-w-4.5 shrink-0 items-center justify-center rounded-full px-1.25 text-2xs leading-4 font-semibold whitespace-nowrap tabular-nums",
        tones[tone],
        className,
      )}
      {...props}
    >
      <span aria-hidden>{shown}</span>
      <span className="sr-only">{label}</span>
    </span>
  )
}

export { CountBadge, formatCount }
