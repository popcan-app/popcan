import { CircleAlert, TriangleAlert } from "lucide-react"
import { useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Checkbox } from "../checkbox"
import { Field } from "../field"
import { Pill } from "../tag"
import {
  groupCapabilities,
  groupState,
  riskyOf,
  toggleGroup,
  toggleId,
  type CapabilityDef,
  type CapabilityGroupDef,
} from "./settings"

const noIds: readonly string[] = []

export interface RiskyPillProps extends Omit<ComponentProps<typeof Pill>, "children" | "tone"> {
  label?: string
}

export interface RiskyPillLabels {
  label: string
}

export const riskyPillLabels: RiskyPillLabels = {
  label: "Risky",
}

function RiskyPill({ label = riskyPillLabels.label, className, ...props }: RiskyPillProps) {
  return (
    <Pill data-risky="true" tone="warn" size="sm" className={cn("align-middle", className)} {...props}>
      <TriangleAlert aria-hidden />
      <span className="min-w-0 truncate">{label}</span>
    </Pill>
  )
}

export interface CapabilityPickerProps extends Omit<ComponentProps<"fieldset">, "defaultValue" | "onChange"> {
  capabilities: readonly CapabilityDef[]
  groups?: readonly CapabilityGroupDef[]
  value?: readonly string[]
  defaultValue?: readonly string[]
  onValueChange?: (ids: readonly string[]) => void
  label: string
  hideLabel?: boolean
  description?: ReactNode
  riskyLabel?: string
  riskySummary?: (count: number, name: string) => ReactNode
  groupLabel?: (group: string) => string
  error?: ReactNode
  emptyText?: ReactNode
}

export interface CapabilityPickerLabels {
  riskyLabel: string
  riskySummary: (count: number, name: string) => string
  groupLabel: (group: string) => string
  emptyText: string
}

export const capabilityPickerLabels: CapabilityPickerLabels = {
  riskyLabel: "Risky",
  riskySummary: (count, name) =>
    count === 1 ? `1 risky capability chosen: ${name}` : `${count} risky capabilities chosen`,
  groupLabel: (group) => `All of ${group}`,
  emptyText: "No capabilities to grant",
}

function CapabilityPicker({
  capabilities,
  groups,
  value,
  defaultValue = noIds,
  onValueChange,
  label,
  hideLabel = false,
  description,
  riskyLabel = capabilityPickerLabels.riskyLabel,
  riskySummary = capabilityPickerLabels.riskySummary,
  groupLabel = capabilityPickerLabels.groupLabel,
  error,
  emptyText = capabilityPickerLabels.emptyText,
  disabled,
  className,
  ...props
}: CapabilityPickerProps) {
  const baseId = useId()
  const [selected, setSelected] = useControllable(value, defaultValue, onValueChange)
  const grouped = useMemo(() => groupCapabilities(capabilities, groups), [capabilities, groups])
  const risky = riskyOf(selected, capabilities)
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const describedBy = [description ? `${baseId}-d` : "", hasError ? `${baseId}-e` : ""].filter(Boolean).join(" ")

  return (
    <fieldset
      data-slot="capability-picker"
      disabled={disabled}
      aria-describedby={describedBy || undefined}
      aria-invalid={hasError || undefined}
      className={cn("m-0 grid min-w-0 gap-3 border-0 p-0", className)}
      {...props}
    >
      <legend className={cn("float-start mb-1 min-w-0 text-sm font-medium", hideLabel && "sr-only")}>{label}</legend>
      {description && (
        <p id={`${baseId}-d`} className="clear-both min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {description}
        </p>
      )}
      {grouped.length === 0 && (
        <p data-slot="capability-picker-empty" className="clear-both min-w-0 text-sm text-muted-foreground">
          {emptyText}
        </p>
      )}
      {grouped.map((group, groupIndex) => {
        const groupId = `${baseId}-g${groupIndex}`
        const state = groupState(group, selected)
        return (
          <div
            key={group.id}
            data-slot="capability-picker-group"
            role="group"
            aria-labelledby={groupId}
            className="clear-both grid min-w-0 gap-2 rounded-lg bg-surface-2 p-3"
          >
            <div className="flex min-w-0 items-center gap-2.5">
              <Checkbox
                aria-label={groupLabel(group.label)}
                checked={state}
                onCheckedChange={() => setSelected(toggleGroup(group, selected))}
              />
              <span
                id={groupId}
                className="min-w-0 flex-1 truncate text-xs font-semibold text-muted-foreground"
                title={group.label}
                dir="auto"
              >
                {group.label}
              </span>
            </div>
            <div className="grid min-w-0 gap-2.5 ps-6.5">
              {group.items.map((capability) => (
                <div
                  key={capability.id}
                  data-slot="capability-picker-item"
                  data-risky={capability.risky || undefined}
                  className="flex min-w-0 flex-wrap items-start gap-x-2 gap-y-1"
                >
                  <Field
                    className="min-w-0 flex-1 basis-40"
                    layout="choice"
                    label={capability.label}
                    description={capability.description}
                  >
                    <Checkbox
                      value={capability.id}
                      checked={selected.includes(capability.id)}
                      onCheckedChange={(checked) => setSelected(toggleId(selected, capability.id, checked === true))}
                    />
                  </Field>
                  {capability.risky && <RiskyPill label={riskyLabel} className="mt-px" />}
                </div>
              ))}
            </div>
          </div>
        )
      })}
      <div aria-live="polite" className="clear-both min-w-0 empty:hidden">
        {risky.length > 0 && (
          <p
            data-slot="capability-picker-risky"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-warn-soft p-2.5 text-xs text-warn [overflow-wrap:anywhere]"
          >
            <TriangleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
            <span className="min-w-0">{riskySummary(risky.length, risky[0]?.label ?? "")}</span>
          </p>
        )}
      </div>
      <div aria-live="polite" className="clear-both min-w-0 empty:hidden">
        {hasError && (
          <p
            id={`${baseId}-e`}
            data-slot="capability-picker-error"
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

export { CapabilityPicker, RiskyPill }
