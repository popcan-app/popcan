import { Pencil, Trash2 } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { DropdownMenuItem, DropdownMenuSeparator } from "../dropdown-menu"
import { MoreMenu } from "../more-menu"
import { StatusDot, type Status } from "../status-dot"
import { Switch } from "../switch"
import { Tag } from "../tag"

export type VpnStatus = "online" | "connecting" | "offline" | "error"

const dotOf: Record<VpnStatus, Status> = {
  online: "ok",
  connecting: "busy",
  offline: "off",
  error: "error",
}

export interface VpnConnectionCardLabels {
  endpoint: string
  handshake: string
  received: string
  sent: string
  routes: string
  noRoutes: string
  connect: (name: string) => string
  menu: (name: string) => string
  edit: string
  remove: string
}

export const defaultVpnConnectionCardLabels: VpnConnectionCardLabels = {
  endpoint: "Endpoint",
  handshake: "Handshake",
  received: "Received",
  sent: "Sent",
  routes: "Routes",
  noRoutes: "Nothing routes here",
  connect: (name) => `Connect ${name}`,
  menu: (name) => `${name} menu`,
  edit: "Edit",
  remove: "Remove",
}

export interface VpnConnectionCardProps extends Omit<ComponentProps<"article">, "children"> {
  name: string
  kind?: string
  badge?: string
  endpoint: string
  status: VpnStatus
  statusText: string
  handshake?: string
  received?: string
  sent?: string
  routes?: readonly string[]
  maxRoutes?: number
  moreRoutes?: (count: number) => string
  onConnect: () => void
  onDisconnect: () => void
  onEdit?: () => void
  onRemove?: () => void
  menuItems?: ReactNode
  disabled?: boolean
  labels?: Partial<VpnConnectionCardLabels>
}

const noRoutes: readonly string[] = []

function moreRoutesDefault(count: number): string {
  return `+${count} more`
}

function Fact({ term, value, mono }: { term: string; value: string; mono?: boolean }) {
  return (
    <div className="grid min-w-0">
      <dt className="truncate text-2xs text-muted-foreground">{term}</dt>
      <dd className={cn("truncate tabular-nums", mono && "font-mono")} dir="ltr" title={value}>
        {value}
      </dd>
    </div>
  )
}

function VpnConnectionCard({
  name,
  kind,
  badge,
  endpoint,
  status,
  statusText,
  handshake,
  received,
  sent,
  routes = noRoutes,
  maxRoutes = 6,
  moreRoutes = moreRoutesDefault,
  onConnect,
  onDisconnect,
  onEdit,
  onRemove,
  menuItems,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: VpnConnectionCardProps) {
  const labels = { ...defaultVpnConnectionCardLabels, ...labelOverrides }
  const on = status === "online" || status === "connecting"
  const cap = Math.max(0, Math.floor(maxRoutes))
  const shownRoutes = routes.slice(0, cap)
  const hiddenRoutes = routes.length - shownRoutes.length
  const hasMenu = Boolean(onEdit || onRemove || menuItems)
  return (
    <article
      data-slot="vpn-connection-card"
      data-status={status}
      aria-label={name}
      aria-busy={status === "connecting" || undefined}
      className={cn(
        "grid min-w-0 content-start gap-2.5 rounded-lg border border-border bg-surface px-3.5 py-3 data-[status=error]:border-danger/35 data-[status=online]:border-ok/35",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        {badge && (
          <span
            aria-hidden
            className={cn(
              "grid size-8.5 shrink-0 place-items-center rounded-lg-plus font-mono text-2xs leading-none font-semibold",
              status === "online" ? "bg-ok-soft text-ok" : "bg-surface-2 text-muted-foreground",
            )}
          >
            {badge.slice(0, 3)}
          </span>
        )}
        <div className="grid min-w-0 flex-1 leading-snug">
          <span className="truncate text-sm font-semibold" title={name} dir="auto">
            {name}
          </span>
          {kind && (
            <span className="truncate text-2xs text-muted-foreground" title={kind} dir="auto">
              {kind}
            </span>
          )}
        </div>
        <Switch
          aria-label={labels.connect(name)}
          checked={on}
          disabled={disabled}
          onCheckedChange={(next) => (next ? onConnect() : onDisconnect())}
        />
      </div>
      <dl className="grid min-w-0 grid-cols-[1.6fr_1fr_1fr_1fr] gap-2 text-xs">
        <Fact term={labels.endpoint} value={endpoint} mono />
        <Fact term={labels.handshake} value={handshake ?? "—"} />
        <Fact term={labels.received} value={received ?? "—"} />
        <Fact term={labels.sent} value={sent ?? "—"} />
      </dl>
      <div className="grid min-w-0 gap-1">
        <span className="text-2xs text-muted-foreground">{labels.routes}</span>
        {shownRoutes.length === 0 ? (
          <span className="text-xs text-muted-foreground">{labels.noRoutes}</span>
        ) : (
          <ul aria-label={labels.routes} className="flex min-w-0 flex-wrap gap-1">
            {shownRoutes.map((route) => (
              <li key={route} className="min-w-0">
                <Tag className="max-w-50">
                  <span className="min-w-0 truncate" dir="auto" title={route}>
                    {route}
                  </span>
                </Tag>
              </li>
            ))}
            {hiddenRoutes > 0 && (
              <li>
                <Tag tone="outline" className="tabular-nums">
                  {moreRoutes(hiddenRoutes)}
                </Tag>
              </li>
            )}
          </ul>
        )}
      </div>
      <div className="flex min-w-0 items-center gap-1.5 text-2xs text-muted-foreground">
        <StatusDot status={dotOf[status]} label={null} />
        <span
          data-slot="vpn-connection-status"
          role="status"
          className={cn("min-w-0 flex-1", status === "error" ? "text-danger [overflow-wrap:anywhere]" : "truncate")}
          dir="auto"
          title={status === "error" ? undefined : statusText}
        >
          {statusText}
        </span>
        {hasMenu && (
          <MoreMenu label={labels.menu(name)} variant="quiet" disabled={disabled}>
            {menuItems}
            {onEdit && (
              <DropdownMenuItem onSelect={onEdit}>
                <Pencil aria-hidden />
                {labels.edit}
              </DropdownMenuItem>
            )}
            {onRemove && (
              <>
                {(menuItems || onEdit) && <DropdownMenuSeparator />}
                <DropdownMenuItem tone="danger" onSelect={onRemove}>
                  <Trash2 aria-hidden />
                  {labels.remove}
                </DropdownMenuItem>
              </>
            )}
          </MoreMenu>
        )}
      </div>
    </article>
  )
}

export { VpnConnectionCard }
