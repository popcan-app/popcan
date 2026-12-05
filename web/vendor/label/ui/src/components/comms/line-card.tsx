import { MessageSquare, Phone } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { DropdownMenuItem, DropdownMenuSeparator } from "../dropdown-menu"
import { MoreMenu } from "../more-menu"
import { Switch } from "../switch"
import { Tag } from "../tag"
import { previewText } from "./comms-format"
import type { MailAccent } from "./mail-account-dot"

export type LineKind = "voice" | "sms"

export interface LineCardDetail {
  label: string
  value: string
}

export interface LineCardLabels {
  enabled: (label: string) => string
  paused: string
  routing: string
  menu: (label: string) => string
  release: string
}

export const defaultLineCardLabels: LineCardLabels = {
  enabled: (label) => `Line ${label}`,
  paused: "Paused",
  routing: "Routing",
  menu: (label) => `${label} menu`,
  release: "Release number",
}

export interface LineCardProps extends Omit<ComponentProps<"article">, "children"> {
  number: string
  label: string
  provider?: string
  kind?: LineKind
  icon?: ReactNode
  accent?: MailAccent
  capabilities?: readonly string[]
  cost?: string
  details?: readonly LineCardDetail[]
  enabled: boolean
  onEnabledChange: (enabled: boolean) => void
  onRouting?: () => void
  onRelease?: () => void
  menuItems?: ReactNode
  disabled?: boolean
  labels?: Partial<LineCardLabels>
}

const accentTone: Record<MailAccent, string> = {
  primary: "bg-primary/16 text-primary",
  ok: "bg-ok/16 text-ok",
  warn: "bg-warn/16 text-warn",
  agent: "bg-agent/16 text-agent",
  danger: "bg-danger/16 text-danger",
  brand: "bg-brand/16 text-brand",
}

const kindIcon: Record<LineKind, ReactNode> = {
  voice: <Phone />,
  sms: <MessageSquare />,
}

const noStrings: readonly string[] = []
const noDetails: readonly LineCardDetail[] = []

function LineCard({
  number,
  label,
  provider,
  kind = "voice",
  icon,
  accent = "primary",
  capabilities = noStrings,
  cost,
  details = noDetails,
  enabled,
  onEnabledChange,
  onRouting,
  onRelease,
  menuItems,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: LineCardProps) {
  const labels = { ...defaultLineCardLabels, ...labelOverrides }
  const shownNumber = previewText(number, 120)
  const shownLabel = previewText(label, 120)
  const keyedCapabilities = capabilities.map((capability, index) => ({ capability, key: `${index}:${capability}` }))
  const keyedDetails = details.map((detail, index) => ({ detail, key: `${index}:${detail.label}` }))
  const sub = [shownLabel, provider ? previewText(provider, 120) : ""].filter(Boolean).join(" · ")
  const hasMenu = Boolean(menuItems || onRelease)
  return (
    <article
      data-slot="line-card"
      data-state={enabled ? "on" : "off"}
      aria-label={`${shownLabel} ${shownNumber}`}
      className={cn(
        "grid min-w-0 content-start gap-2.5 rounded-lg border border-border bg-surface px-3.5 py-3",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden
          className={cn(
            "squircle grid size-9 shrink-0 place-items-center rounded-xl [&_svg]:size-4",
            accentTone[accent],
            !enabled && "opacity-60",
          )}
        >
          {icon ?? kindIcon[kind]}
        </span>
        <div className={cn("grid min-w-0 flex-1", !enabled && "opacity-60")}>
          <span
            dir="ltr"
            className="min-w-0 truncate text-start font-mono text-base font-semibold tabular-nums"
            title={shownNumber}
          >
            {shownNumber}
          </span>
          <span className="min-w-0 truncate text-2xs text-muted-foreground" dir="auto" title={sub}>
            {sub}
          </span>
        </div>
        <Switch
          aria-label={labels.enabled(shownLabel)}
          checked={enabled}
          disabled={disabled}
          onCheckedChange={onEnabledChange}
        />
      </div>
      {(capabilities.length > 0 || !enabled || cost) && (
        <div className="flex min-w-0 flex-wrap items-center gap-1 text-xs">
          {keyedCapabilities.map(({ capability, key }) => (
            <Tag key={key} className="max-w-full">
              <span className="min-w-0 truncate" dir="auto" title={capability}>
                {capability}
              </span>
            </Tag>
          ))}
          {!enabled && <Tag tone="warn">{labels.paused}</Tag>}
          {cost && <span className="ms-auto text-xs text-muted-foreground tabular-nums">{cost}</span>}
        </div>
      )}
      {details.length > 0 && (
        <dl
          className={cn(
            "grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1 text-xs",
            !enabled && "opacity-60",
          )}
        >
          {keyedDetails.map(({ detail, key }) => (
            <div key={key} className="contents">
              <dt className="max-w-24 truncate text-muted-foreground" title={detail.label}>
                {detail.label}
              </dt>
              <dd className="min-w-0 truncate" dir="auto" title={detail.value}>
                {detail.value}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {(onRouting || hasMenu) && (
        <div className="flex min-w-0 items-center justify-between gap-2">
          {onRouting ? (
            <Button size="sm" variant="flat" disabled={disabled} onClick={onRouting} className="max-w-full">
              <span className="min-w-0 truncate">{labels.routing}</span>
            </Button>
          ) : (
            <span />
          )}
          {hasMenu && (
            <MoreMenu label={labels.menu(shownLabel)} disabled={disabled}>
              {menuItems}
              {onRelease && (
                <>
                  {menuItems && <DropdownMenuSeparator />}
                  <DropdownMenuItem tone="danger" onSelect={onRelease}>
                    {labels.release}
                  </DropdownMenuItem>
                </>
              )}
            </MoreMenu>
          )}
        </div>
      )}
    </article>
  )
}

export { LineCard }
