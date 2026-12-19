import { Check, ChevronDown, ChevronUp } from "lucide-react"
import { Select as SelectPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { menuItem, menuLabel, menuSeparator, popover } from "../lib/overlay"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export type SelectProps = ComponentProps<typeof SelectPrimitive.Root>

function Select({ disabled, required, ...props }: SelectProps) {
  const field = useFieldControl({ disabled, required })
  return <SelectPrimitive.Root disabled={field.disabled} required={field.required} {...props} />
}

const triggerTones = {
  neutral: "bg-muted text-muted-foreground",
  primary: "bg-primary-soft text-primary",
  agent: "bg-agent-soft text-agent",
  ok: "bg-ok-soft text-ok",
  warn: "bg-warn-soft text-warn",
  danger: "bg-danger-soft text-danger",
} as const

export type SelectTriggerTone = keyof typeof triggerTones

export interface SelectTriggerProps extends Omit<ComponentProps<typeof SelectPrimitive.Trigger>, "children"> {
  placeholder?: ReactNode
  start?: ReactNode
  variant?: "field" | "pill"
  tone?: SelectTriggerTone
}

function SelectTrigger({
  className,
  placeholder,
  start,
  variant = "field",
  tone = "neutral",
  ...props
}: SelectTriggerProps) {
  const { labelId: _labelId, required: _required, ...field } = useFieldControl(props)
  const pill = variant === "pill"
  return (
    <SelectPrimitive.Trigger
      data-slot="select-trigger"
      data-variant={variant}
      data-tone={pill ? tone : undefined}
      {...props}
      {...field}
      className={cn(
        "flex min-w-0 items-center text-start outline-hidden disabled:opacity-45 [&_svg]:size-3.5 [&_svg]:shrink-0",
        "focus-visible:ring-2 focus-visible:ring-ring aria-invalid:inset-ring aria-invalid:inset-ring-danger",
        pill
          ? cn(
              "inline-flex min-h-6.5 max-w-full justify-between gap-1 rounded-full ps-2.25 pe-1.5 text-xs font-medium",
              triggerTones[tone],
            )
          : "min-h-7 w-full gap-1.5 rounded-md border border-control bg-muted ps-2.5 pe-2 text-body text-foreground data-[state=open]:bg-selected data-placeholder:text-muted-foreground",
        className,
      )}
    >
      {start && (
        <span data-slot="select-start" className={cn("flex shrink-0 items-center", !pill && "text-muted-foreground")}>
          {start}
        </span>
      )}
      <span
        data-slot="select-value"
        className={cn(
          "flex min-w-0 flex-1 items-center *:min-w-0 *:flex-1 *:truncate",
          !pill && "[&_svg]:text-muted-foreground",
        )}
      >
        <SelectPrimitive.Value dir="auto" placeholder={placeholder} />
      </span>
      <SelectPrimitive.Icon asChild>
        <ChevronDown aria-hidden data-slot="select-icon" className={pill ? "opacity-70" : "text-muted-foreground"} />
      </SelectPrimitive.Icon>
    </SelectPrimitive.Trigger>
  )
}

const scrollButton = "flex min-h-6 items-center justify-center text-muted-foreground [&_svg]:size-4"

export type SelectContentProps = ComponentProps<typeof SelectPrimitive.Content>

function SelectContent({ className, children, position = "popper", sideOffset = 4, ...props }: SelectContentProps) {
  return (
    <SelectPrimitive.Portal>
      <SelectPrimitive.Content
        data-slot="select-content"
        position={position}
        sideOffset={position === "popper" ? sideOffset : undefined}
        collisionPadding={8}
        className={cn(
          popover,
          "relative max-h-[min(20rem,var(--radix-select-content-available-height))] max-w-80 min-w-44 overflow-hidden origin-(--radix-select-content-transform-origin)",
          position === "popper" && "w-full min-w-(--radix-select-trigger-width)",
          className,
        )}
        {...props}
      >
        <SelectPrimitive.ScrollUpButton data-slot="select-scroll-up" className={scrollButton}>
          <ChevronUp aria-hidden />
        </SelectPrimitive.ScrollUpButton>
        <SelectPrimitive.Viewport data-slot="select-viewport" className="p-1">
          {children}
        </SelectPrimitive.Viewport>
        <SelectPrimitive.ScrollDownButton data-slot="select-scroll-down" className={scrollButton}>
          <ChevronDown aria-hidden />
        </SelectPrimitive.ScrollDownButton>
      </SelectPrimitive.Content>
    </SelectPrimitive.Portal>
  )
}

export interface SelectItemProps extends Omit<ComponentProps<typeof SelectPrimitive.Item>, "children"> {
  children: ReactNode
  description?: ReactNode
  icon?: ReactNode
}

function SelectItem({ className, children, description, icon, textValue, ...props }: SelectItemProps) {
  const label = typeof children === "string" ? children : undefined
  return (
    <SelectPrimitive.Item
      data-slot="select-item"
      textValue={textValue ?? label}
      className={cn(menuItem, "items-start py-1 pe-7", className)}
      {...props}
    >
      <span className="flex min-w-0 flex-1 flex-col">
        <SelectPrimitive.ItemText asChild>
          <span data-slot="select-item-text" className="flex min-w-0 items-center gap-2">
            {icon}
            <span data-slot="select-item-label" dir="auto" title={label} className="min-w-0 truncate">
              {children}
            </span>
          </span>
        </SelectPrimitive.ItemText>
        {description && (
          <span
            data-slot="select-item-description"
            dir="auto"
            className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
          >
            {description}
          </span>
        )}
      </span>
      <SelectPrimitive.ItemIndicator className="absolute end-2 top-1.5 grid size-4 place-items-center">
        <Check aria-hidden className="text-foreground!" />
      </SelectPrimitive.ItemIndicator>
    </SelectPrimitive.Item>
  )
}

export type SelectGroupProps = ComponentProps<typeof SelectPrimitive.Group>

function SelectGroup(props: SelectGroupProps) {
  return <SelectPrimitive.Group data-slot="select-group" {...props} />
}

export type SelectLabelProps = ComponentProps<typeof SelectPrimitive.Label>

function SelectLabel({ className, ...props }: SelectLabelProps) {
  return <SelectPrimitive.Label data-slot="select-label" className={cn(menuLabel, className)} {...props} />
}

export type SelectSeparatorProps = ComponentProps<typeof SelectPrimitive.Separator>

function SelectSeparator({ className, ...props }: SelectSeparatorProps) {
  return <SelectPrimitive.Separator data-slot="select-separator" className={cn(menuSeparator, className)} {...props} />
}

export { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger }
