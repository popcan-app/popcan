import { CircleAlert } from "lucide-react"
import { useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { RadioGroup, RadioGroupItem } from "../radio-group"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Switch } from "../switch"
import type { DeviceMode } from "./device-text"

export interface NewDeviceValues {
  name: string
  mode: DeviceMode
  version: string
  economy: boolean
}

export interface NewDeviceErrors {
  name?: ReactNode
  version?: ReactNode
  form?: ReactNode
}

export interface NewDeviceVersion {
  value: string
  label: string
  description?: string
  disabled?: boolean
}

export interface NewDeviceText {
  name: string
  namePlaceholder: string
  mode: string
  eco: string
  ecoDescription: string
  alwaysOn: string
  alwaysOnDescription: string
  onDemand: string
  onDemandDescription: string
  version: string
  economy: string
  economyDescription: string
  submit: string
  cancel: string
}

export const defaultNewDeviceText: NewDeviceText = {
  name: "Name",
  namePlaceholder: "My device",
  mode: "Mode",
  eco: "Eco",
  ecoDescription: "Sleeps when idle and streams at a lower frame rate.",
  alwaysOn: "Always on",
  alwaysOnDescription: "Runs all the time and comes back after the server restarts.",
  onDemand: "On demand",
  onDemandDescription: "Sleeps until you open it and holds a slot only while in use.",
  version: "System version",
  economy: "Economy mode",
  economyDescription: "Uses less memory and processor time at a lower frame rate.",
  submit: "Create",
  cancel: "Cancel",
}

const modes: readonly DeviceMode[] = ["eco", "on-demand", "always-on"]

const maxSegmentedVersions = 4

export function emptyNewDevice(versions: readonly NewDeviceVersion[]): NewDeviceValues {
  return { name: "", mode: "on-demand", version: versions.find((v) => !v.disabled)?.value ?? "", economy: false }
}

export interface NewDeviceFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children" | "defaultValue"> {
  versions: readonly NewDeviceVersion[]
  value?: NewDeviceValues
  defaultValue?: NewDeviceValues
  onValueChange?: (values: NewDeviceValues) => void
  onSubmit: (values: NewDeviceValues) => void
  onCancel?: () => void
  errors?: NewDeviceErrors
  pending?: boolean
  nameMaxLength?: number
  text?: Partial<NewDeviceText>
}

function NewDeviceForm({
  versions,
  value,
  defaultValue,
  onValueChange,
  onSubmit,
  onCancel,
  errors,
  pending = false,
  nameMaxLength = 64,
  text: textOverrides,
  className,
  ...props
}: NewDeviceFormProps) {
  const text = useMemo(() => ({ ...defaultNewDeviceText, ...textOverrides }), [textOverrides])
  const [values, setValues] = useControllable(value, defaultValue ?? emptyNewDevice(versions), onValueChange)
  const update = (patch: Partial<NewDeviceValues>) => setValues({ ...values, ...patch })
  const modeText: Record<DeviceMode, { label: string; description: string }> = {
    eco: { label: text.eco, description: text.ecoDescription },
    "always-on": { label: text.alwaysOn, description: text.alwaysOnDescription },
    "on-demand": { label: text.onDemand, description: text.onDemandDescription },
  }
  const pickVersion = (next: string) => update({ version: next })

  return (
    <form
      data-slot="new-device-form"
      noValidate
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (!pending) onSubmit(values)
      }}
      {...props}
    >
      <fieldset disabled={pending} className="m-0 grid min-w-0 gap-4 border-0 p-0">
        <Field label={text.name} error={errors?.name} required>
          <Input
            name="name"
            autoComplete="off"
            spellCheck={false}
            maxLength={nameMaxLength}
            placeholder={text.namePlaceholder}
            value={values.name}
            onChange={(event) => update({ name: event.target.value })}
          />
        </Field>
        <Field label={text.mode}>
          <RadioGroup
            value={values.mode}
            onValueChange={(next) => {
              const mode = modes.find((m) => m === next)
              if (mode) update({ mode })
            }}
          >
            {modes.map((mode) => (
              <RadioGroupItem
                key={mode}
                value={mode}
                label={modeText[mode].label}
                description={modeText[mode].description}
              />
            ))}
          </RadioGroup>
        </Field>
        {versions.length > 1 && (
          <Field label={text.version} error={errors?.version}>
            {versions.length <= maxSegmentedVersions ? (
              <SegmentedControl className="w-full" value={values.version} onValueChange={pickVersion}>
                {versions.map((version) => (
                  <SegmentedControlItem
                    key={version.value}
                    value={version.value}
                    disabled={version.disabled}
                    title={version.description}
                  >
                    {version.label}
                  </SegmentedControlItem>
                ))}
              </SegmentedControl>
            ) : (
              <RadioGroup value={values.version} onValueChange={pickVersion}>
                {versions.map((version) => (
                  <RadioGroupItem
                    key={version.value}
                    value={version.value}
                    disabled={version.disabled}
                    label={version.label}
                    description={version.description}
                  />
                ))}
              </RadioGroup>
            )}
          </Field>
        )}
        <Field layout="row" label={text.economy} description={text.economyDescription}>
          <Switch name="economy" checked={values.economy} onCheckedChange={(economy) => update({ economy })} />
        </Field>
      </fieldset>
      <div aria-live="polite" className="min-w-0 empty:hidden">
        {errors?.form && (
          <p
            data-slot="new-device-form-error"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-danger-soft p-2.5 text-sm text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0">{errors.form}</span>
          </p>
        )}
      </div>
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        {onCancel && (
          <Button variant="ghost" disabled={pending} onClick={onCancel}>
            {text.cancel}
          </Button>
        )}
        <Button type="submit" variant="primary" loading={pending}>
          {text.submit}
        </Button>
      </div>
    </form>
  )
}

export { NewDeviceForm }
