import type { ComponentProps, ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Chip } from "./tag"

export interface ChipGroupItem {
  value: string
  label: string
  count?: ReactNode
  disabled?: boolean
}

export interface ChipGroupProps extends Omit<ComponentProps<"div">, "children" | "defaultValue" | "onChange"> {
  items: readonly ChipGroupItem[]
  label: string
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
}

function ChipGroup({ items, label, value, defaultValue, onValueChange, className, ...props }: ChipGroupProps) {
  const [current, setCurrent] = useControllable(value, defaultValue ?? items[0]?.value ?? "", onValueChange)
  return (
    <div
      data-slot="chip-group"
      role="group"
      aria-label={label}
      className={cn("flex max-w-full min-w-0 flex-wrap items-center gap-1.5", className)}
      {...props}
    >
      {items.map((item) => (
        <Chip
          key={item.value}
          data-value={item.value}
          pressed={item.value === current}
          count={item.count}
          disabled={item.disabled}
          title={item.label}
          onClick={() => setCurrent(item.value)}
        >
          {item.label}
        </Chip>
      ))}
    </div>
  )
}

export { ChipGroup }
