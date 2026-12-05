import type { ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Select, SelectContent, SelectItem, SelectTrigger, type SelectProps } from "../select"

export interface SettingsSelectOption {
  value: string
  label: string
  disabled?: boolean
}

export interface SettingsSelectProps extends Omit<SelectProps, "children"> {
  label: string
  options: readonly (string | SettingsSelectOption)[]
  placeholder?: ReactNode
  invalid?: boolean
  className?: string
}

export function settingsSelectOptions(options: readonly (string | SettingsSelectOption)[]): SettingsSelectOption[] {
  const seen = new Set<string>()
  const out: SettingsSelectOption[] = []
  for (const option of options) {
    const item = typeof option === "string" ? { value: option, label: option } : option
    if (item.value === "" || seen.has(item.value)) continue
    seen.add(item.value)
    out.push(item)
  }
  return out
}

function SettingsSelect({ label, options, placeholder, invalid, className, ...props }: SettingsSelectProps) {
  return (
    <Select {...props}>
      <SelectTrigger
        data-slot="settings-select"
        aria-label={label}
        aria-invalid={invalid || undefined}
        placeholder={placeholder}
        className={cn("w-auto max-w-55", className)}
      />
      <SelectContent>
        {settingsSelectOptions(options).map((option) => (
          <SelectItem key={option.value} value={option.value} disabled={option.disabled}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

export { SettingsSelect }
