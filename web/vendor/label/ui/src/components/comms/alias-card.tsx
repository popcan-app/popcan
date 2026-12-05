import { Globe, Trash2, TriangleExclamationPoint } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { CopyButton } from "../data-display/copy-button"
import { DropdownMenuItem, DropdownMenuSeparator } from "../dropdown-menu"
import { MoreMenu } from "../more-menu"
import { Switch } from "../switch"
import { Tag } from "../tag"
import { previewText } from "./comms-format"

export interface AliasCardLabels {
  enabled: (address: string) => string
  copy: (address: string) => string
  copied: string
  menu: (address: string) => string
  remove: string
  mails: (count: number) => string
}

export const defaultAliasCardLabels: AliasCardLabels = {
  enabled: (address) => `Alias ${address}`,
  copy: (address) => `Copy ${address}`,
  copied: "Copied",
  menu: (address) => `Menu for ${address}`,
  remove: "Delete alias",
  mails: (count) => (count === 1 ? "mail" : "mails"),
}

export interface AliasCardProps extends Omit<ComponentProps<"article">, "children"> {
  address: string
  purpose?: string
  detail?: string
  icon?: ReactNode
  mails: number
  last?: string
  enabled: boolean
  onEnabledChange: (enabled: boolean) => void
  onCopy?: () => void
  copied?: boolean
  warning?: string
  onRemove?: () => void
  menuItems?: ReactNode
  disabled?: boolean
  labels?: Partial<AliasCardLabels>
}

const globe = <Globe />

function AliasCard({
  address,
  purpose,
  detail,
  icon,
  mails,
  last,
  enabled,
  onEnabledChange,
  onCopy,
  copied = false,
  warning,
  onRemove,
  menuItems,
  disabled = false,
  labels: labelOverrides,
  className,
  ...props
}: AliasCardProps) {
  const labels = { ...defaultAliasCardLabels, ...labelOverrides }
  const shown = previewText(address, 254)
  const count = Math.max(0, Math.floor(Number.isFinite(mails) ? mails : 0))
  const sub = [purpose, detail].filter(Boolean).join(" · ")
  return (
    <article
      data-slot="alias-card"
      data-state={enabled ? "on" : "off"}
      data-warning={warning ? true : undefined}
      aria-label={shown}
      className={cn(
        "flex min-h-14 min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1.5 py-2 ps-3 pe-2.5 data-warning:bg-danger/5",
        className,
      )}
      {...props}
    >
      <span aria-hidden className={cn("grid size-5 shrink-0 place-items-center", !enabled && "opacity-50")}>
        {icon ?? (
          <span className="squircle grid size-5 place-items-center rounded-md bg-muted text-muted-foreground [&_svg]:size-3.5">
            {globe}
          </span>
        )}
      </span>
      <span className={cn("grid min-w-0 flex-1 basis-48 leading-snug", !enabled && "opacity-50")}>
        <span className="min-w-0 truncate font-mono text-xs font-medium" dir="ltr" title={shown}>
          {shown}
        </span>
        {sub && (
          <span className="min-w-0 truncate text-2xs text-muted-foreground" dir="auto" title={sub}>
            {sub}
          </span>
        )}
        {warning && (
          <Tag size="sm" tone="danger" className="mt-0.75 justify-self-start">
            <TriangleExclamationPoint aria-hidden />
            <span className="min-w-0 truncate" dir="auto" title={warning}>
              {warning}
            </span>
          </Tag>
        )}
      </span>
      <span className="ms-auto flex shrink-0 items-center gap-2.5">
        <span className={cn("grid justify-items-end leading-tight", !enabled && "opacity-50")}>
          <b className="text-base font-semibold tabular-nums">{count}</b>
          <span className="text-2xs text-muted-foreground">{labels.mails(count)}</span>
        </span>
        {last && (
          <span className="min-w-14 text-end text-2xs whitespace-nowrap text-muted-foreground tabular-nums">
            {last}
          </span>
        )}
        {onCopy && (
          <CopyButton copied={copied} copyLabel={labels.copy(shown)} copiedLabel={labels.copied} onClick={onCopy} />
        )}
        <Switch
          aria-label={labels.enabled(shown)}
          checked={enabled}
          disabled={disabled}
          onCheckedChange={onEnabledChange}
        />
        {(menuItems || onRemove) && (
          <MoreMenu label={labels.menu(shown)} disabled={disabled}>
            {menuItems}
            {onRemove && (
              <>
                {menuItems && <DropdownMenuSeparator />}
                <DropdownMenuItem tone="danger" onSelect={onRemove}>
                  <Trash2 aria-hidden />
                  {labels.remove}
                </DropdownMenuItem>
              </>
            )}
          </MoreMenu>
        )}
      </span>
    </article>
  )
}

export { AliasCard }
