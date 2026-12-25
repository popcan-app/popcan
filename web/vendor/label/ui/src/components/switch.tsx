import { motion } from "motion/react"
import { Switch as SwitchPrimitive } from "radix-ui"
import type { ComponentProps } from "react"
import { cn } from "../lib/utils"
import { spring } from "../motion/tokens"
import { useFieldControl } from "./field"

export type SwitchProps = ComponentProps<typeof SwitchPrimitive.Root>

function Switch({ className, ...props }: SwitchProps) {
  const { labelId: _labelId, ...field } = useFieldControl(props)
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      {...props}
      {...field}
      className={cn(
        "relative inline-flex h-4.5 w-7.5 shrink-0 items-center rounded-full border border-transparent bg-control p-px before:absolute before:-inset-1",
        "data-[state=checked]:justify-end data-[state=checked]:bg-primary",
        "dark:data-[state=unchecked]:bg-hover dark:not-aria-invalid:data-[state=unchecked]:border-control",
        "aria-invalid:border-danger disabled:opacity-45",
        className,
      )}
    >
      <SwitchPrimitive.Thumb asChild>
        <motion.span
          layout
          transition={spring.indicator}
          data-slot="switch-thumb"
          className="block size-3.5 rounded-full bg-paper shadow-indicator in-data-[state=checked]:bg-primary-foreground dark:in-data-[state=unchecked]:bg-muted-foreground"
        />
      </SwitchPrimitive.Thumb>
    </SwitchPrimitive.Root>
  )
}

export { Switch }
