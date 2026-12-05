import { cn } from "../../lib/utils"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  type SelectTriggerProps,
  type SelectTriggerTone,
} from "../select"

export interface LevelOption<Level extends string = string> {
  value: Level
  label: string
  tone?: SelectTriggerTone
}

export interface LevelSelectLabels {
  valueText: (subject: string, level: string) => string
  placeholder: string
}

export const levelSelectLabels: LevelSelectLabels = {
  valueText: (subject, level) => `${subject}: ${level}`,
  placeholder: "Not set",
}

export interface LevelSelectProps<Level extends string = string> extends Omit<
  SelectTriggerProps,
  "tone" | "variant" | "value" | "defaultValue" | "placeholder" | "onChange" | "dir"
> {
  label: string
  value: Level | undefined
  options: readonly LevelOption<Level>[]
  onValueChange: (level: Level) => void
  align?: "start" | "center" | "end"
  valueText?: (subject: string, level: string) => string
  placeholder?: string
}

function LevelSelect<Level extends string = string>({
  label,
  value,
  options,
  onValueChange,
  align = "end",
  valueText = levelSelectLabels.valueText,
  placeholder = levelSelectLabels.placeholder,
  disabled,
  className,
  ...props
}: LevelSelectProps<Level>) {
  const current = options.find((option) => option.value === value)
  return (
    <Select
      value={current ? current.value : ""}
      disabled={disabled || options.length === 0}
      onValueChange={(next) => {
        const picked = options.find((option) => option.value === next)
        if (picked && picked.value !== value) onValueChange(picked.value)
      }}
    >
      <SelectTrigger
        data-slot="level-select"
        variant="pill"
        tone={current?.tone ?? "neutral"}
        placeholder={placeholder}
        aria-label={valueText(label, current?.label ?? placeholder)}
        className={cn("squircle", className)}
        {...props}
      />
      <SelectContent align={align}>
        {options.map((option) => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

export { LevelSelect }
