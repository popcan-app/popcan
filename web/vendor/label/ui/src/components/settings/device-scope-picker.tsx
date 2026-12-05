import { CircleAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Checkbox } from "../checkbox"
import { Field } from "../field"
import { RadioGroup, RadioGroupItem } from "../radio-group"
import { toggleId, type DeviceScope } from "./settings"

export interface ScopeDevice {
  id: string
  name: string
  description?: string
  disabled?: boolean
}

export interface DeviceScopeText {
  all: string
  allDescription: string
  some: string
  someDescription: string
  noDevices: string
  more: (count: number) => string
}

export const deviceScopePickerLabels: DeviceScopeText = {
  all: "All devices",
  allDescription: "Including devices you add later.",
  some: "Chosen devices",
  someDescription: "Only the devices ticked below.",
  noDevices: "There are no devices yet.",
  more: (count) => (count === 1 ? "1 more device is not shown" : `${count} more devices are not shown`),
}

const allDevices: DeviceScope = { mode: "all" }

export interface DeviceScopePickerProps extends Omit<ComponentProps<"fieldset">, "defaultValue" | "onChange"> {
  devices: readonly ScopeDevice[]
  value?: DeviceScope
  defaultValue?: DeviceScope
  onValueChange?: (scope: DeviceScope) => void
  label: string
  hideLabel?: boolean
  error?: ReactNode
  maxItems?: number
  text?: Partial<DeviceScopeText>
}

function DeviceScopePicker({
  devices,
  value,
  defaultValue = allDevices,
  onValueChange,
  label,
  hideLabel = false,
  error,
  maxItems = 100,
  text: overrides,
  disabled,
  className,
  ...props
}: DeviceScopePickerProps) {
  const text = { ...deviceScopePickerLabels, ...overrides }
  const baseId = useId()
  const [scope, setScope] = useControllable(value, defaultValue, onValueChange)
  const chosen = scope.mode === "some" ? scope.ids : []
  const cap = Math.max(0, Math.floor(Number.isFinite(maxItems) ? maxItems : 0))
  const shown = devices.slice(0, cap)
  const hidden = devices.length - shown.length
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  return (
    <fieldset
      data-slot="device-scope-picker"
      data-mode={scope.mode}
      disabled={disabled}
      aria-describedby={hasError ? `${baseId}-e` : undefined}
      aria-invalid={hasError || undefined}
      className={cn("m-0 grid min-w-0 gap-2 border-0 p-0", className)}
      {...props}
    >
      <legend className={cn("mb-1 min-w-0 text-sm font-medium", hideLabel && "sr-only")}>{label}</legend>
      <RadioGroup
        aria-label={label}
        value={scope.mode}
        onValueChange={(mode) => setScope(mode === "some" ? { mode: "some", ids: chosen } : allDevices)}
      >
        <RadioGroupItem value="all" label={text.all} description={text.allDescription} />
        <RadioGroupItem value="some" label={text.some} description={text.someDescription} />
      </RadioGroup>
      {scope.mode === "some" && (
        <div
          data-slot="device-scope-picker-list"
          role="group"
          aria-label={text.some}
          className="grid max-h-64 min-w-0 gap-2.5 overflow-y-auto rounded-lg bg-surface-2 p-3 [scrollbar-width:thin]"
        >
          {devices.length === 0 && <p className="min-w-0 text-sm text-muted-foreground">{text.noDevices}</p>}
          {shown.map((device) => (
            <Field
              key={device.id}
              data-slot="device-scope-picker-item"
              layout="choice"
              label={device.name}
              description={device.description}
              disabled={device.disabled}
            >
              <Checkbox
                value={device.id}
                checked={chosen.includes(device.id)}
                onCheckedChange={(checked) =>
                  setScope({ mode: "some", ids: toggleId(chosen, device.id, checked === true) })
                }
              />
            </Field>
          ))}
          {hidden > 0 && <p className="min-w-0 text-xs text-muted-foreground tabular-nums">{text.more(hidden)}</p>}
        </div>
      )}
      <div aria-live="polite" className="min-w-0 empty:hidden">
        {hasError && (
          <p
            id={`${baseId}-e`}
            data-slot="device-scope-picker-error"
            className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
    </fieldset>
  )
}

export { DeviceScopePicker }
