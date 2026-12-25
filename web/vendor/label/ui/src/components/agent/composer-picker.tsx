import { ChevronDown } from "lucide-react"
import type { ReactNode } from "react"
import { Button, type ButtonProps } from "../button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  type DropdownMenuContentProps,
} from "../dropdown-menu"

export interface ComposerPickerLabels {
  label: string
  triggerLabel: (label: string, value: string) => string
}

export const composerPickerLabels: ComposerPickerLabels = {
  label: "Agent",
  triggerLabel: (label, value) => `${label}: ${value}`,
}

export interface ComposerOption {
  value: string
  label: string
  disabled?: boolean
}

export interface ComposerPickerProps extends Omit<ButtonProps, "children" | "value" | "asChild" | "loading"> {
  options: readonly ComposerOption[]
  value: string
  onValueChange: (value: string) => void
  label?: string
  triggerLabel?: ComposerPickerLabels["triggerLabel"]
  icon?: ReactNode
  align?: DropdownMenuContentProps["align"]
  /** More menu items, such as a link to the settings of the agents. */
  children?: ReactNode
}

function ComposerPicker({
  options,
  value,
  onValueChange,
  label = composerPickerLabels.label,
  triggerLabel = composerPickerLabels.triggerLabel,
  icon,
  align,
  variant = "quiet",
  children,
  ...props
}: ComposerPickerProps) {
  const shown = options.find((option) => option.value === value)?.label ?? label
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          data-slot="composer-picker"
          variant={variant}
          title={shown}
          aria-label={shown === label ? label : triggerLabel(label, shown)}
          {...props}
        >
          {icon}
          <span className="min-w-0 truncate" dir="auto">
            {shown}
          </span>
          <ChevronDown aria-hidden className="size-3! opacity-70" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align={align}>
        <DropdownMenuRadioGroup aria-label={label} value={value} onValueChange={onValueChange}>
          {options.map((option) => (
            <DropdownMenuRadioItem key={option.value} value={option.value} disabled={option.disabled}>
              {option.label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        {children && (
          <>
            <DropdownMenuSeparator />
            {children}
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export { ComposerPicker }
