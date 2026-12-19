import { Smartphone, Tablet } from "lucide-react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useId, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import {
  type DeviceKind,
  type DeviceState,
  deviceStateDot,
  deviceStateLabels,
  isTransition,
} from "../device/device-state"
import type { RadioGroupProps } from "../radio-group"
import { Skeleton } from "../skeleton"
import { StatusDot } from "../status-dot"

export interface PickableDevice {
  id: string
  name: string
  state: DeviceState
  kind?: DeviceKind
  detail?: string
  stateLabel?: string
  disabled?: boolean
  disabledReason?: string
}

export interface DevicePickerProps extends Omit<RadioGroupProps, "children" | "orientation" | "asChild"> {
  devices: readonly PickableDevice[]
  label: string
  limit?: number
  onShowMore?: () => void
  moreLabel?: (hidden: number) => string
  loading?: boolean
  empty?: ReactNode
}

const kindIcons = { phone: <Smartphone />, tablet: <Tablet /> }

export interface DevicePickerLabels {
  moreLabel: (hidden: number) => string
  empty: string
}

export const devicePickerLabels: DevicePickerLabels = {
  moreLabel: (hidden) => `${hidden} more`,
  empty: "No devices yet",
}

function DevicePicker({
  devices,
  label,
  limit = 20,
  onShowMore,
  moreLabel = devicePickerLabels.moreLabel,
  loading = false,
  empty = devicePickerLabels.empty,
  className,
  ...props
}: DevicePickerProps) {
  const base = useId()
  const cap = Math.max(0, Math.floor(Number.isFinite(limit) ? limit : 20))
  const shown = devices.slice(0, cap)
  const hidden = devices.length - shown.length

  if (loading) {
    return (
      <div
        data-slot="device-picker"
        role="group"
        aria-busy
        aria-label={label}
        className={cn("grid min-w-0 gap-1.5", className)}
      >
        <Skeleton className="h-12 rounded-xl" />
        <Skeleton className="h-12 rounded-xl" />
      </div>
    )
  }
  if (devices.length === 0) {
    return (
      <p
        data-slot="device-picker"
        className={cn("min-w-0 py-3 text-center text-sm text-muted-foreground [overflow-wrap:anywhere]", className)}
      >
        {empty}
      </p>
    )
  }

  return (
    <div data-slot="device-picker" className={cn("grid min-w-0 gap-1.5", className)}>
      <RadioGroupPrimitive.Root
        data-slot="device-picker-list"
        aria-label={label}
        orientation="vertical"
        className="grid min-w-0 gap-1.5"
        {...props}
      >
        {shown.map((device, index) => {
          const stateText = device.stateLabel ?? deviceStateLabels[device.state]
          const reasonId = device.disabled && device.disabledReason ? `${base}-${index}-reason` : undefined
          return (
            <RadioGroupPrimitive.Item
              key={device.id}
              value={device.id}
              disabled={device.disabled}
              aria-describedby={reasonId}
              data-slot="device-picker-item"
              className={cn(
                "group flex min-h-12 w-full min-w-0 items-center gap-3 rounded-xl bg-surface px-3 py-2 text-start inset-ring inset-ring-border",
                "not-disabled:hover:bg-hover data-[state=checked]:bg-primary-soft data-[state=checked]:inset-ring-2 data-[state=checked]:inset-ring-primary",
                "outline-hidden focus-visible:ring-3 focus-visible:ring-ring/40 disabled:opacity-45",
              )}
            >
              <span
                aria-hidden
                className="grid size-8 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4"
              >
                {kindIcons[device.kind ?? "phone"]}
              </span>
              <span className="grid min-w-0 flex-1 leading-tight">
                <span className="truncate text-sm font-medium" title={device.name} dir="auto">
                  {device.name}
                </span>
                <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                  <StatusDot
                    status={deviceStateDot(device.state)}
                    label={null}
                    className={cn(isTransition(device.state) && "motion-safe:animate-pulse")}
                  />
                  <span className="min-w-0 truncate" title={stateText}>
                    {stateText}
                    {device.detail && <span dir="auto"> · {device.detail}</span>}
                  </span>
                </span>
                {reasonId && (
                  <span id={reasonId} className="min-w-0 text-2xs text-muted-foreground [overflow-wrap:anywhere]">
                    {device.disabledReason}
                  </span>
                )}
              </span>
              <span
                aria-hidden
                className="grid size-4 shrink-0 place-items-center rounded-full bg-surface inset-ring inset-ring-input group-data-[state=checked]:bg-primary group-data-[state=checked]:inset-ring-primary"
              >
                <RadioGroupPrimitive.Indicator className="size-1.5 rounded-full bg-primary-foreground" />
              </span>
            </RadioGroupPrimitive.Item>
          )
        })}
      </RadioGroupPrimitive.Root>
      {hidden > 0 &&
        (onShowMore ? (
          <Button variant="quiet" size="sm" className="justify-self-start" onClick={onShowMore}>
            {moreLabel(hidden)}
          </Button>
        ) : (
          <p className="text-xs text-muted-foreground tabular-nums">{moreLabel(hidden)}</p>
        ))}
    </div>
  )
}

export { DevicePicker }
