import { TriangleAlert } from "lucide-react"
import { useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { isKeyboardMode, keyboardModes, type KeyboardMode } from "../device/stage-controls-state"
import { InspectorGroup, KeyValueList } from "../inspector"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Switch } from "../switch"
import {
  idleLabel,
  idleOptions,
  retryNote,
  type DeviceControl,
  type DeviceMode,
  type DeviceRetry,
  type IdleLabels,
  type RetryLabels,
} from "./device-text"

export interface DeviceInspectorText extends IdleLabels, RetryLabels {
  deviceGroup: string
  mode: string
  eco: string
  alwaysOn: string
  onDemand: string
  idle: string
  idleAlwaysOn: string
  screenOff: string
  screenOffDescription: string
  economy: string
  economyDescription: string
  controlGroup: string
  control: string
  you: string
  agent: string
  keyboard: string
  keyboardModes: Record<KeyboardMode, string>
  retryGroup: string
  retryNow: string
}

export const deviceInspectorLabels: DeviceInspectorText = {
  deviceGroup: "Device",
  mode: "Mode",
  eco: "Eco",
  alwaysOn: "Always",
  onDemand: "Demand",
  idle: "Sleep when idle",
  idleAlwaysOn: "Always-on devices never sleep.",
  screenOff: "Screen off",
  screenOffDescription: "Keeps running with the screen dark.",
  economy: "Economy",
  economyDescription: "Lower frame rate and resolution.",
  controlGroup: "Control",
  control: "Who drives",
  you: "You",
  agent: "Agent",
  keyboard: "Keyboard",
  keyboardModes: { device: "On-screen", passthrough: "Your keyboard" },
  retryGroup: "Waking up",
  retryNow: "Try now",
  idleNever: "Never",
  idleHours: (hours) => (hours === 1 ? "1 hour" : `${hours} hours`),
  idleMinutes: (minutes) => `${minutes} min`,
  retryWithReason: (attempts, reason, time) =>
    attempts === 1
      ? `Didn't come back after 1 try: ${reason}. Next try at ${time} UTC`
      : `Didn't come back after ${attempts} tries: ${reason}. Next try at ${time} UTC`,
  retryWithoutReason: (attempts, time) =>
    attempts === 1
      ? `Didn't come back after 1 try. Next try at ${time} UTC`
      : `Didn't come back after ${attempts} tries. Next try at ${time} UTC`,
}

export const deviceModes: readonly DeviceMode[] = ["eco", "always-on", "on-demand"]
const controls: readonly DeviceControl[] = ["you", "agent"]

function pick<T extends string>(options: readonly T[], value: string): T | undefined {
  return options.find((option) => option === value)
}

export interface DeviceInspectorProps extends Omit<ComponentProps<"div">, "children"> {
  mode: DeviceMode
  onModeChange: (mode: DeviceMode) => void
  modes?: readonly DeviceMode[]
  details?: ReactNode
  children?: ReactNode
  idleTimeout?: number
  onIdleTimeoutChange?: (seconds: number) => void
  idleChoices?: readonly number[]
  formatIdle?: (seconds: number) => string
  screenOff?: boolean
  onScreenOffChange?: (screenOff: boolean) => void
  economy?: boolean
  onEconomyChange?: (economy: boolean) => void
  control: DeviceControl
  onControlChange: (control: DeviceControl) => void
  controlDisabledReason?: string
  keyboardMode?: KeyboardMode
  onKeyboardModeChange?: (mode: KeyboardMode) => void
  keyboardDisabledReason?: string
  retry?: DeviceRetry
  formatRetry?: (retry: DeviceRetry) => string
  onRetryNow?: () => void
  retryPending?: boolean
  disabled?: boolean
  text?: Partial<DeviceInspectorText>
}

function DeviceInspector({
  mode,
  onModeChange,
  modes = deviceModes,
  details,
  children,
  idleTimeout = 0,
  onIdleTimeoutChange,
  idleChoices,
  formatIdle,
  screenOff = false,
  onScreenOffChange,
  economy = false,
  onEconomyChange,
  control,
  onControlChange,
  controlDisabledReason,
  keyboardMode = "device",
  onKeyboardModeChange,
  keyboardDisabledReason,
  retry,
  formatRetry,
  onRetryNow,
  retryPending = false,
  disabled = false,
  text: textOverrides,
  className,
  ...props
}: DeviceInspectorProps) {
  const text = useMemo(() => ({ ...deviceInspectorLabels, ...textOverrides }), [textOverrides])
  const sleeps = mode !== "always-on"
  const modeLabels: Record<DeviceMode, string> = {
    eco: text.eco,
    "always-on": text.alwaysOn,
    "on-demand": text.onDemand,
  }
  const shownModes = modes.includes(mode) ? modes : [...modes, mode]
  const modeOptions = deviceModes
    .filter((value) => shownModes.includes(value))
    .map((value) => ({ value, label: modeLabels[value] }))
  const idle = idleOptions(idleTimeout, idleChoices).map((seconds) => ({
    value: String(seconds),
    label: formatIdle ? formatIdle(seconds) : idleLabel(seconds, text),
  }))
  const keyboardOptions = keyboardModes.map((value) => ({ value, label: text.keyboardModes[value] }))
  const controlOptions = [
    { value: "you", label: text.you },
    { value: "agent", label: text.agent },
  ]

  return (
    <div data-slot="device-inspector" className={cn("grid min-w-0", className)} {...props}>
      {retry && (
        <InspectorGroup data-slot="device-inspector-retry" title={text.retryGroup}>
          <div role="status" className="flex min-w-0 items-start gap-2 rounded-lg bg-warn-soft p-2.5 text-sm">
            <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warn" />
            <p className="min-w-0 flex-1 [overflow-wrap:anywhere]" dir="auto">
              {formatRetry ? formatRetry(retry) : retryNote(retry, text)}
            </p>
          </div>
          {onRetryNow && (
            <div className="flex min-w-0 flex-wrap gap-2">
              <Button size="sm" loading={retryPending} disabled={disabled} onClick={onRetryNow}>
                {text.retryNow}
              </Button>
            </div>
          )}
        </InspectorGroup>
      )}
      <InspectorGroup title={text.deviceGroup}>
        <KeyValueList>
          <InlineRow label={text.mode}>
            {(labelId) => (
              <Choice
                labelId={labelId}
                options={modeOptions}
                value={mode}
                disabled={disabled}
                onValueChange={(value) => {
                  const next = pick(deviceModes, value)
                  if (next) onModeChange(next)
                }}
              />
            )}
          </InlineRow>
          {details}
          {onIdleTimeoutChange && (
            <InlineRow label={text.idle} description={sleeps ? undefined : text.idleAlwaysOn}>
              {(labelId, descriptionId) => (
                <Choice
                  labelId={labelId}
                  descriptionId={descriptionId}
                  options={idle}
                  value={String(Math.max(0, Math.floor(Number.isFinite(idleTimeout) ? idleTimeout : 0)))}
                  disabled={disabled || !sleeps}
                  onValueChange={(value) => {
                    const seconds = Number(value)
                    if (Number.isFinite(seconds)) onIdleTimeoutChange(seconds)
                  }}
                />
              )}
            </InlineRow>
          )}
          {onScreenOffChange && (
            <InlineRow label={text.screenOff} description={text.screenOffDescription}>
              {(labelId, descriptionId) => (
                <Switch
                  aria-labelledby={labelId}
                  aria-describedby={descriptionId}
                  checked={screenOff}
                  disabled={disabled}
                  onCheckedChange={onScreenOffChange}
                />
              )}
            </InlineRow>
          )}
          {onEconomyChange && (
            <InlineRow label={text.economy} description={text.economyDescription}>
              {(labelId, descriptionId) => (
                <Switch
                  aria-labelledby={labelId}
                  aria-describedby={descriptionId}
                  checked={economy}
                  disabled={disabled}
                  onCheckedChange={onEconomyChange}
                />
              )}
            </InlineRow>
          )}
        </KeyValueList>
      </InspectorGroup>
      {children}
      <InspectorGroup title={text.controlGroup}>
        <KeyValueList>
          <InlineRow label={text.control} description={controlDisabledReason}>
            {(labelId, descriptionId) => (
              <Choice
                labelId={labelId}
                descriptionId={descriptionId}
                options={controlOptions}
                value={control}
                disabled={disabled || Boolean(controlDisabledReason)}
                onValueChange={(value) => {
                  const next = pick(controls, value)
                  if (next) onControlChange(next)
                }}
              />
            )}
          </InlineRow>
          {onKeyboardModeChange && (
            <InlineRow label={text.keyboard} description={keyboardDisabledReason}>
              {(labelId, descriptionId) => (
                <Choice
                  labelId={labelId}
                  descriptionId={descriptionId}
                  options={keyboardOptions}
                  value={keyboardMode}
                  disabled={disabled || Boolean(keyboardDisabledReason)}
                  onValueChange={(value) => {
                    if (isKeyboardMode(value)) onKeyboardModeChange(value)
                  }}
                />
              )}
            </InlineRow>
          )}
        </KeyValueList>
      </InspectorGroup>
    </div>
  )
}

interface InlineRowProps {
  label: ReactNode
  description?: ReactNode
  children: (labelId: string, descriptionId: string | undefined) => ReactNode
}

function InlineRow({ label, description, children }: InlineRowProps) {
  const id = useId()
  const descriptionId = description ? `${id}-description` : undefined
  return (
    <div
      data-slot="device-inspector-row"
      className="flex min-h-8.5 min-w-0 flex-wrap items-center justify-between gap-x-2.5 gap-y-1 px-2.5 py-1 text-sm not-first:border-t not-first:border-border"
    >
      <dt className="grid min-w-0 flex-1 basis-24">
        <span id={`${id}-label`} className="truncate text-muted-foreground" dir="auto">
          {label}
        </span>
        {description && (
          <span id={descriptionId} className="text-2xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {description}
          </span>
        )}
      </dt>
      <dd className="flex max-w-full min-w-0 shrink-0 justify-end">{children(`${id}-label`, descriptionId)}</dd>
    </div>
  )
}

interface ChoiceProps {
  labelId: string
  descriptionId?: string
  options: readonly { value: string; label: string }[]
  value: string
  disabled: boolean
  onValueChange: (value: string) => void
}

function Choice({ labelId, descriptionId, options, value, disabled, onValueChange }: ChoiceProps) {
  return (
    <SegmentedControl
      aria-labelledby={labelId}
      aria-describedby={descriptionId}
      value={value}
      disabled={disabled}
      onValueChange={onValueChange}
      className="max-w-full"
    >
      {options.map((option) => (
        <SegmentedControlItem key={option.value} value={option.value}>
          {option.label}
        </SegmentedControlItem>
      ))}
    </SegmentedControl>
  )
}

export { DeviceInspector }
