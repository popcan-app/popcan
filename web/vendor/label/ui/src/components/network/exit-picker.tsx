import { ChevronDown } from "lucide-react"
import type { ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, type ButtonProps } from "../button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "../dropdown-menu"
import { ExitTag } from "./exit-tag"
import { findExit, type RouteExit } from "./routing"

export interface ExitPickerProps extends Omit<ButtonProps, "children" | "value" | "onChange"> {
  label: string
  exits: readonly RouteExit[]
  value: string
  onValueChange: (id: string) => void
  heading?: ReactNode
}

function ExitPicker({ label, exits, value, onValueChange, heading, disabled, className, ...props }: ExitPickerProps) {
  const current = findExit(exits, value)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild disabled={disabled}>
        <Button
          data-slot="exit-picker"
          size="sm"
          variant="ghost"
          aria-label={`${label}: ${current.label}`}
          disabled={disabled}
          className={cn("max-w-full min-w-0 gap-1 px-1", className)}
          {...props}
        >
          <ExitTag label={current.label} tone={current.tone} icon={current.icon} className="min-w-0" />
          <ChevronDown aria-hidden className="text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {heading && <DropdownMenuLabel>{heading}</DropdownMenuLabel>}
        <DropdownMenuRadioGroup value={value} onValueChange={onValueChange}>
          {exits.map((exit) => (
            <DropdownMenuRadioItem key={exit.id} value={exit.id}>
              <span className="min-w-0 truncate" dir="auto" title={exit.label}>
                {exit.label}
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export { ExitPicker }
