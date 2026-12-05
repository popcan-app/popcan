import { BellOff, Info } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { SwitchRow } from "../inspector"
import { SettingsGroup } from "./settings-layout"

export interface PushToggle {
  id: string
  label: string
  description?: string
  checked: boolean
  disabled?: boolean
  disabledReason?: string
  needsPermission?: boolean
}

export interface PushGroup {
  id: string
  title: string
  items: readonly PushToggle[]
}

export type PushPermission = "default" | "granted" | "denied" | "unsupported"

export interface PushSettingsText {
  askTitle: string
  askDescription: string
  ask: string
  denied: string
  unsupported: string
}

export const defaultPushSettingsText: PushSettingsText = {
  askTitle: "Allow notifications in this browser",
  askDescription: "The browser asks once. You can change it later in its site settings.",
  ask: "Allow",
  denied: "This browser blocks notifications from Popcan. Allow them in the browser's site settings.",
  unsupported: "This browser cannot show push notifications.",
}

export interface PushSettingsProps extends Omit<ComponentProps<"div">, "children"> {
  groups: readonly PushGroup[]
  onCheckedChange: (id: string, checked: boolean) => void
  permission?: PushPermission
  onRequestPermission?: () => void
  requesting?: boolean
  footer?: ReactNode
  text?: Partial<PushSettingsText>
}

function PushSettings({
  groups,
  onCheckedChange,
  permission = "granted",
  onRequestPermission,
  requesting = false,
  footer,
  text: overrides,
  className,
  ...props
}: PushSettingsProps) {
  const text = { ...defaultPushSettingsText, ...overrides }
  const blocked = permission === "denied" || permission === "unsupported"
  return (
    <div
      data-slot="push-settings"
      data-permission={permission}
      className={cn("grid min-w-0 gap-5", className)}
      {...props}
    >
      {permission === "default" && (
        <div
          data-slot="push-settings-ask"
          className="flex min-w-0 flex-wrap items-center gap-3 rounded-lg bg-primary-soft px-3 py-2.5 text-xs"
        >
          <Info aria-hidden className="size-4 shrink-0 text-primary" />
          <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
            <p className="min-w-0 font-medium [overflow-wrap:anywhere]">{text.askTitle}</p>
            <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{text.askDescription}</p>
          </div>
          {onRequestPermission && (
            <Button size="sm" variant="primary" loading={requesting} onClick={onRequestPermission}>
              {text.ask}
            </Button>
          )}
        </div>
      )}
      {blocked && (
        <p
          data-slot="push-settings-blocked"
          role="status"
          className="flex min-w-0 items-start gap-1.5 rounded-lg bg-warn-soft px-3 py-2.5 text-xs text-warn [overflow-wrap:anywhere]"
        >
          <BellOff aria-hidden className="mt-0.5 size-4 shrink-0" />
          <span className="min-w-0">{permission === "denied" ? text.denied : text.unsupported}</span>
        </p>
      )}
      {groups.map((group) => (
        <SettingsGroup key={group.id} title={group.title}>
          {group.items.map((item) => (
            <SwitchRow
              key={item.id}
              className="px-3 py-2.5"
              label={item.label}
              description={item.disabled && item.disabledReason ? item.disabledReason : item.description}
              checked={item.checked}
              disabled={item.disabled || (blocked && item.needsPermission)}
              onCheckedChange={(checked) => onCheckedChange(item.id, checked)}
            />
          ))}
        </SettingsGroup>
      ))}
      {footer}
    </div>
  )
}

export { PushSettings }
