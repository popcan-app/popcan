import { Check, Minus } from "lucide-react"
import { Checkbox as CheckboxPrimitive } from "radix-ui"
import type { ComponentProps } from "react"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export type CheckboxProps = ComponentProps<typeof CheckboxPrimitive.Root>

function Checkbox({ className, ...props }: CheckboxProps) {
  const { labelId: _labelId, ...field } = useFieldControl(props)
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      {...props}
      {...field}
      className={cn(
        "group relative grid size-4 shrink-0 place-items-center rounded-xs border border-control bg-surface text-primary-foreground before:absolute before:-inset-1",
        "data-[state=checked]:border-primary data-[state=checked]:bg-primary data-[state=indeterminate]:border-primary data-[state=indeterminate]:bg-primary",
        "aria-invalid:border-danger disabled:opacity-45",
        className,
      )}
    >
      <CheckboxPrimitive.Indicator data-slot="checkbox-indicator" className="grid place-items-center [&_svg]:size-3">
        <Check aria-hidden strokeWidth={3} className="group-data-[state=indeterminate]:hidden" />
        <Minus aria-hidden strokeWidth={3} className="hidden group-data-[state=indeterminate]:block" />
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  )
}

export { Checkbox }
