import { Bot } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Meter } from "../meter"
import { Tag } from "../tag"

export type BackendStatus = "connected" | "signin" | "signing" | "off" | "error"

const statusTones = {
  connected: "ok",
  signin: "warn",
  signing: "agent",
  off: "neutral",
  error: "danger",
} as const

export interface BackendUsage {
  value: number
  max: number
  label: string
  valueText: string
}

export interface BackendCardLabels {
  defaultLabel: string
  modelLabel: string
  statusLabels: Record<BackendStatus, string>
}

export const backendCardLabels: BackendCardLabels = {
  defaultLabel: "Default",
  modelLabel: "Model",
  statusLabels: {
    connected: "Connected",
    signin: "Sign in",
    signing: "Signing in",
    off: "Off",
    error: "Error",
  },
}

export interface BackendCardProps extends Omit<ComponentProps<"article">, "title"> {
  headingAs?: "h2" | "h3" | "h4"
  name: string
  via?: string
  status: BackendStatus
  icon?: ReactNode
  isDefault?: boolean
  defaultLabel?: string
  statusLabels?: Partial<Record<BackendStatus, string>>
  model?: string
  modelLabel?: string
  usage?: BackendUsage
  note?: ReactNode
  actions?: ReactNode
}

function BackendCard({
  name,
  via,
  status,
  icon,
  isDefault = false,
  defaultLabel = backendCardLabels.defaultLabel,
  statusLabels,
  model,
  modelLabel = backendCardLabels.modelLabel,
  usage,
  note,
  actions,
  headingAs: Heading = "h3",
  className,
  children,
  ...props
}: BackendCardProps) {
  const titleId = useId()
  const active = status === "connected"
  return (
    <article
      data-slot="backend-card"
      data-status={status}
      aria-labelledby={titleId}
      className={cn(
        "squircle grid min-w-0 content-start gap-1.5 rounded-xl bg-surface p-3 inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <div data-slot="backend-card-header" className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden
          className={cn(
            "squircle grid size-7 shrink-0 place-items-center rounded-lg [&_svg]:size-4",
            active ? "bg-agent text-agent-foreground" : "bg-muted text-muted-foreground",
          )}
        >
          {icon ?? <Bot />}
        </span>
        <div className="grid min-w-0 flex-1">
          <span className="flex min-w-0 items-center gap-1.5">
            <Heading id={titleId} className="min-w-0 truncate text-sm font-semibold" dir="auto" title={name}>
              {name}
            </Heading>
            {isDefault && (
              <Tag size="sm" tone="primary">
                {defaultLabel}
              </Tag>
            )}
          </span>
          {via && (
            <span className="min-w-0 truncate text-xs text-muted-foreground" dir="auto" title={via}>
              {via}
            </span>
          )}
        </div>
        <Tag data-slot="backend-card-status" tone={statusTones[status]}>
          {statusLabels?.[status] ?? backendCardLabels.statusLabels[status]}
        </Tag>
      </div>
      {model && (
        <div className="flex min-h-8.5 min-w-0 items-center justify-between gap-2.5 py-1.5 text-sm">
          <span className="shrink-0 text-muted-foreground">{modelLabel}</span>
          <span className="min-w-0 truncate font-mono" dir="ltr" title={model}>
            {model}
          </span>
        </div>
      )}
      {usage && (
        <div data-slot="backend-card-usage" className="grid min-w-0 gap-1.5 pb-1 text-xs">
          <div className="flex min-w-0 items-center justify-between gap-3">
            <span className="min-w-0 truncate text-muted-foreground">{usage.label}</span>
            <span className="shrink-0 tabular-nums">{usage.valueText}</span>
          </div>
          <Meter
            value={usage.value}
            max={usage.max}
            label={usage.label}
            valueText={usage.valueText}
            tone="agent"
            thresholds={{ warn: 0.8, danger: 1 }}
          />
        </div>
      )}
      {note && <p className="my-0.5 min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{note}</p>}
      {children}
      {actions && (
        <div data-slot="backend-card-actions" className="flex min-w-0 flex-wrap items-center gap-1.5">
          {actions}
        </div>
      )}
    </article>
  )
}

export { BackendCard }
