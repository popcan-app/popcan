import { ArrowRight } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export type NeedsYouTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

const tones: Record<NeedsYouTone, string> = {
  neutral: "[--ny:var(--color-muted-foreground)]",
  primary: "[--ny:var(--color-primary)]",
  agent: "[--ny:var(--color-agent)]",
  ok: "[--ny:var(--color-ok)]",
  warn: "[--ny:var(--color-warn)]",
  danger: "[--ny:var(--color-danger)]",
}

export interface NeedsYouCardProps extends Omit<ComponentProps<"button">, "title" | "children" | "value"> {
  tone?: NeedsYouTone
  icon: ReactNode
  value?: ReactNode
  title: string
  action?: string
}

function NeedsYouCard({
  tone = "agent",
  icon,
  value,
  title,
  action,
  type = "button",
  className,
  ...props
}: NeedsYouCardProps) {
  return (
    <button
      data-slot="needs-you-card"
      data-tone={tone}
      type={type}
      className={cn(
        "squircle grid min-w-0 grid-rows-[auto_auto_1fr] gap-0.75 rounded-2xl p-3 text-start text-foreground shadow-raise",
        "bg-[color-mix(in_oklab,var(--ny)_11%,var(--color-surface))] not-disabled:hover:bg-[color-mix(in_oklab,var(--ny)_16%,var(--color-surface))] disabled:opacity-45",
        tones[tone],
        className,
      )}
      {...props}
    >
      <span className="flex min-w-0 items-center justify-between gap-2">
        <span
          data-slot="needs-you-card-icon"
          aria-hidden
          className="squircle grid size-6.5 shrink-0 place-items-center rounded-lg bg-(--ny)/18 text-(--ny) [&_svg]:size-3.5"
        >
          {icon}
        </span>
        {value !== undefined && (
          <b
            data-slot="needs-you-card-value"
            dir="auto"
            className="min-w-0 truncate text-[1.375rem] leading-none font-semibold tracking-tight text-[color-mix(in_oklab,var(--ny)_75%,var(--color-foreground))] tabular-nums"
          >
            {value}
          </b>
        )}
      </span>
      <span data-slot="needs-you-card-title" className="mt-1.5 truncate text-xs font-medium" dir="auto" title={title}>
        {title}
      </span>
      {action && (
        <span
          data-slot="needs-you-card-action"
          className="inline-flex min-w-0 items-center gap-0.5 self-end justify-self-start text-2xs font-semibold text-[color-mix(in_oklab,var(--ny)_80%,var(--color-foreground))] [&_svg]:size-3.5 [&_svg]:shrink-0 rtl:[&_svg]:-scale-x-100"
        >
          <span className="min-w-0 truncate">{action}</span>
          <ArrowRight aria-hidden />
        </span>
      )}
    </button>
  )
}

export interface NeedsYouItemProps extends Omit<ComponentProps<"button">, "title" | "children"> {
  tone?: NeedsYouTone
  icon: ReactNode
  title: string
  from?: ReactNode
  time?: ReactNode
}

function NeedsYouItem({
  tone = "agent",
  icon,
  title,
  from,
  time,
  type = "button",
  className,
  ...props
}: NeedsYouItemProps) {
  return (
    <button
      data-slot="needs-you-item"
      data-tone={tone}
      type={type}
      className={cn(
        "squircle grid min-h-12 w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 rounded-2xl p-1.5 text-start",
        "not-disabled:hover:bg-surface/60 disabled:opacity-45",
        tones[tone],
        className,
      )}
      {...props}
    >
      <span
        data-slot="needs-you-item-icon"
        aria-hidden
        className="squircle grid size-7.5 place-items-center rounded-lg bg-surface text-(--ny) inset-ring-[0.5px] inset-ring-(--ny)/25 [&_svg]:size-3.5"
      >
        {icon}
      </span>
      <span className="grid min-w-0 leading-tight">
        <span className="truncate text-body font-medium" dir="auto" title={title}>
          {title}
        </span>
        {from && <span className="truncate text-label text-muted-foreground">{from}</span>}
      </span>
      {time ? <span className="self-start pt-1 text-2xs text-muted-foreground tabular-nums">{time}</span> : <span />}
    </button>
  )
}

export { NeedsYouCard, NeedsYouItem }
