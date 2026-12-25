import { motion } from "motion/react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { Children, createContext, isValidElement, use, useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { useNarrow } from "../lib/use-narrow"
import { cn } from "../lib/utils"
import { spring } from "../motion/tokens"
import { useFieldControl } from "./field"
import { Select, SelectContent, SelectItem, SelectTrigger } from "./select"

const SegmentedContext = createContext("")

const mostInRow = 3

export interface SegmentedControlProps extends Omit<ComponentProps<typeof RadioGroupPrimitive.Root>, "orientation"> {
  /** `auto` turns four items or more into a list button on narrow screens. */
  fold?: "auto" | "never"
}

interface ListItem {
  value: string
  label: ReactNode
  disabled?: boolean
}

function listItems(children: ReactNode): ListItem[] | null {
  const items: ListItem[] = []
  for (const child of Children.toArray(children)) {
    if (!isValidElement<SegmentedControlItemProps>(child) || child.type !== SegmentedControlItem) return null
    const { value, disabled, children: label } = child.props
    if (value === "") return null
    items.push({ value, disabled, label: child.props["aria-label"] ?? label })
  }
  return items
}

function SegmentedControl({
  className,
  fold = "auto",
  value: valueProp,
  defaultValue,
  onValueChange,
  ...props
}: SegmentedControlProps) {
  const groupId = useId()
  const narrow = useNarrow()
  const [value, setValue] = useControllable<string>(valueProp ?? undefined, defaultValue ?? "", onValueChange)
  const { labelId, id: _id, ...field } = useFieldControl(props)
  const items = narrow && fold === "auto" ? listItems(props.children) : null

  if (items && items.length > mostInRow) {
    return (
      <Select
        value={value}
        onValueChange={setValue}
        disabled={props.disabled}
        required={props.required}
        name={props.name}
      >
        <SelectTrigger
          data-folded
          id={props.id}
          aria-describedby={props["aria-describedby"]}
          aria-invalid={props["aria-invalid"]}
          aria-label={props["aria-label"]}
          aria-labelledby={props["aria-labelledby"]}
          className={cn("w-full text-base", className)}
        />
        <SelectContent>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value} disabled={item.disabled}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    )
  }

  return (
    <SegmentedContext value={groupId}>
      <RadioGroupPrimitive.Root
        data-slot="segmented-control"
        aria-labelledby={props["aria-label"] ? undefined : labelId}
        orientation="horizontal"
        {...props}
        {...field}
        value={value}
        onValueChange={setValue}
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
          className="absolute inset-0 -z-10 rounded-sm-plus bg-indicator shadow-indicator"
        />
      </RadioGroupPrimitive.Indicator>
      {typeof children === "string" ? <span className="truncate">{children}</span> : children}
    </RadioGroupPrimitive.Item>
  )
}

export { SegmentedControl, SegmentedControlItem }
