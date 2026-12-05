import { useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { RadioGroup, RadioGroupItem } from "../radio-group"
import type { VaultKind } from "./vault"
import { VaultKindIcon } from "./vault-kind-icon"

export interface EntryTypeOption {
  kind: VaultKind
  label: string
  description?: string
  end?: ReactNode
  meta?: ReactNode
  disabled?: boolean
}

export interface EntryTypePickerProps extends Omit<
  ComponentProps<"div">,
  "children" | "defaultValue" | "dir" | "onChange"
> {
  label: string
  disabled?: boolean
  required?: boolean
  name?: string
  dir?: "ltr" | "rtl"
  options: readonly EntryTypeOption[]
  value?: VaultKind | null
  defaultValue?: VaultKind
  onValueChange?: (kind: VaultKind) => void
}

function EntryTypeItem({ option }: { option: EntryTypeOption }) {
  const icon = useMemo(() => <VaultKindIcon kind={option.kind} size="sm" />, [option.kind])
  return (
    <RadioGroupItem
      value={option.kind}
      label={option.label}
      description={option.description}
      icon={icon}
      end={option.end}
      meta={option.meta}
      disabled={option.disabled}
    />
  )
}

function EntryTypePicker({
  label,
  options,
  value,
  defaultValue,
  onValueChange,
  className,
  ...props
}: EntryTypePickerProps) {
  const kinds = new Set<string>(options.map((option) => option.kind))
  return (
    <RadioGroup
      data-slot="entry-type-picker"
      variant="card"
      aria-label={label}
      value={value === null ? "" : value}
      defaultValue={defaultValue}
      onValueChange={(next) => {
        const option = options.find((candidate) => candidate.kind === next)
        if (option && kinds.has(next)) onValueChange?.(option.kind)
      }}
      className={cn("grid-cols-[repeat(auto-fill,minmax(11rem,1fr))]", className)}
      {...props}
    >
      {options.map((option) => (
        <EntryTypeItem key={option.kind} option={option} />
      ))}
    </RadioGroup>
  )
}

export { EntryTypePicker }
