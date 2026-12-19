import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Tag } from "../tag"
import { ActorIcon } from "./actor-tag"
import { vaultKindLabels, type ActorKind, type VaultKind } from "./vault"
import { VaultKindIcon } from "./vault-kind-icon"

export interface VaultRisk {
  label: string
  tone?: "warn" | "danger"
}

export interface VaultRowProps extends Omit<ComponentProps<"button">, "children"> {
  kind: VaultKind
  name: string
  detail?: string
  kindLabel?: string
  actor?: ReactNode
  by?: ActorKind
  byLabel?: string
  risk?: VaultRisk
  selected?: boolean
}

function VaultRow({
  kind,
  name,
  detail,
  kindLabel,
  actor,
  by,
  byLabel,
  risk,
  selected = false,
  type = "button",
  className,
  ...props
}: VaultRowProps) {
  return (
    <button
      data-slot="vault-row"
      data-kind={kind}
      type={type}
      aria-current={selected || undefined}
      className={cn(
        "flex min-h-11.5 w-full min-w-0 items-center gap-2.5 rounded-lg px-2 py-1.5 text-start text-sm outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45 aria-[current=true]:bg-selected",
        className,
      )}
      {...props}
    >
      <VaultKindIcon kind={kind} />
      <span className="grid min-w-0 flex-1 leading-tight">
        <span className="truncate font-medium" dir="auto" title={name}>
          {name}
        </span>
        <span className="flex min-w-0 items-center gap-1 text-2xs text-muted-foreground">
          <span className="sr-only">{kindLabel ?? vaultKindLabels[kind]}</span>
          {detail && (
            <span className="min-w-0 truncate font-mono" dir="auto" title={detail}>
              {detail}
            </span>
          )}
        </span>
      </span>
      {(risk || actor || by) && (
        <span className="flex max-w-[45%] min-w-0 shrink-0 flex-wrap items-center justify-end gap-1.5">
          {risk && (
            <Tag data-slot="vault-row-risk" tone={risk.tone ?? "warn"} size="sm" title={risk.label}>
              {risk.label}
            </Tag>
          )}
          {actor}
          {by && <ActorIcon data-slot="vault-row-by" actor={by} label={byLabel} />}
        </span>
      )}
    </button>
  )
}

export { VaultRow }
