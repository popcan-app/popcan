import { TriangleExclamationPoint } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { DropdownMenuItem, DropdownMenuSeparator } from "../dropdown-menu"
import { MoreMenu } from "../more-menu"
import { Tag } from "../tag"
import { previewText } from "./comms-format"
import { MailAccountDot, type MailAccent } from "./mail-account-dot"

export interface AccountCardLabels {
  menu: (name: string) => string
  remove: string
  reconnect: string
  error: string
}

export const defaultAccountCardLabels: AccountCardLabels = {
  menu: (name) => `${name} menu`,
  remove: "Remove",
  reconnect: "Sign in again",
  error: "Error",
}

export interface AccountCardProps extends Omit<ComponentProps<"article">, "children"> {
  name: string
  address: string
  kind?: string
  accent?: MailAccent
  status?: string
  error?: string
  onReconnect?: () => void
  onRemove?: () => void
  menuItems?: ReactNode
  disabled?: boolean
  labels?: Partial<AccountCardLabels>
}

function AccountCard({
  name,
  address,
  kind,
  accent = "primary",
  status,
  error,
  onReconnect,
  onRemove,
  menuItems,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: AccountCardProps) {
  const labels = { ...defaultAccountCardLabels, ...labelOverrides }
  const shownName = previewText(name, 120)
  const shownAddress = previewText(address, 254)
  const shownError = error ? previewText(error, 280) : ""
  const failed = shownError !== ""
  const hasMenu = Boolean(menuItems || onRemove)
  return (
    <article
      data-slot="account-card"
      data-state={failed ? "error" : "ok"}
      aria-label={shownName}
      className={cn(
        "grid min-w-0 content-start gap-2 rounded-lg border border-border bg-surface p-3 data-[state=error]:border-danger/35",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <MailAccountDot accent={accent} />
        <div className="grid min-w-0 flex-1">
          <span className="min-w-0 truncate text-sm font-medium" dir="auto" title={shownName}>
            {shownName}
          </span>
          <span className="min-w-0 truncate font-mono text-2xs text-muted-foreground" dir="ltr" title={shownAddress}>
            {shownAddress}
          </span>
        </div>
        {hasMenu && (
          <MoreMenu label={labels.menu(shownName)} disabled={disabled}>
            {menuItems}
            {onRemove && (
              <>
                {menuItems && <DropdownMenuSeparator />}
                <DropdownMenuItem tone="danger" onSelect={onRemove}>
                  {labels.remove}
                </DropdownMenuItem>
              </>
            )}
          </MoreMenu>
        )}
      </div>
      {(kind || status || failed) && (
        <div className="flex min-w-0 flex-wrap gap-1">
          {kind && (
            <Tag className="max-w-full">
              <span className="min-w-0 truncate" dir="auto" title={kind}>
                {kind}
              </span>
            </Tag>
          )}
          {failed ? (
            <Tag tone="danger" className="max-w-full">
              <TriangleExclamationPoint aria-hidden />
              <span className="min-w-0 truncate">{labels.error}</span>
            </Tag>
          ) : (
            status && (
              <Tag tone="ok" className="max-w-full">
                <span className="min-w-0 truncate" dir="auto" title={status}>
                  {status}
                </span>
              </Tag>
            )
          )}
        </div>
      )}
      {failed && (
        <p data-slot="account-card-error" dir="auto" className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]">
          {shownError}
        </p>
      )}
      {failed && onReconnect && (
        <div className="flex min-w-0 flex-wrap gap-2">
          <Button size="sm" disabled={disabled} onClick={onReconnect} className="max-w-full">
            <span className="min-w-0 truncate">{labels.reconnect}</span>
          </Button>
        </div>
      )}
    </article>
  )
}

export { AccountCard }
