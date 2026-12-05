import { motion } from "motion/react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { createContext, use, useId, type ComponentProps } from "react"
import { cn } from "../lib/utils"
import { spring } from "../motion/tokens"
import { useFieldControl } from "./field"

const SegmentedContext = createContext("")

export type SegmentedControlProps = Omit<ComponentProps<typeof RadioGroupPrimitive.Root>, "orientation">

function SegmentedControl({ className, ...props }: SegmentedControlProps) {
  const groupId = useId()
  const { labelId, id: _id, ...field } = useFieldControl(props)
  return (
    <SegmentedContext value={groupId}>
      <RadioGroupPrimitive.Root
        data-slot="segmented-control"
        aria-labelledby={props["aria-label"] ? undefined : labelId}
        orientation="horizontal"
        {...props}
        {...field}
        className={cn(
          "inline-flex max-w-full min-w-0 shrink-0 items-stretch rounded-md-plus bg-hover p-0.5 aria-invalid:inset-ring aria-invalid:inset-ring-danger",
          className,
        )}
      />
    </SegmentedContext>
  )
}

export type SegmentedControlItemProps = ComponentProps<typeof RadioGroupPrimitive.Item>

function SegmentedControlItem({ className, children, ...props }: SegmentedControlItemProps) {
  const groupId = use(SegmentedContext)
  return (
    <RadioGroupPrimitive.Item
      data-slot="segmented-control-item"
      {...props}
      className={cn(
        "relative isolate inline-flex min-h-6 min-w-0 items-center justify-center gap-1.5 rounded-sm-plus px-2.5 text-sm font-medium whitespace-nowrap text-muted-foreground",
        "data-[state=checked]:text-foreground not-disabled:hover:text-foreground disabled:opacity-45 [&_svg]:size-4 [&_svg]:shrink-0",
        className,
      )}
    >
      <RadioGroupPrimitive.Indicator asChild>
        <motion.span
          layoutId={`${groupId}-indicator`}
          transition={spring.indicator}
          aria-hidden
          className="absolute inset-0 -z-10 rounded-sm-plus bg-surface shadow-indicator"
        />
      </RadioGroupPrimitive.Indicator>
      {typeof children === "string" ? <span className="truncate">{children}</span> : children}
    </RadioGroupPrimitive.Item>
  )
}

export { SegmentedControl, SegmentedControlItem }
