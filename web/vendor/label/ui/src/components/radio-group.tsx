import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { createContext, use, useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export type RadioGroupVariant = "default" | "row" | "card"

const VariantContext = createContext<RadioGroupVariant>("default")

const groupLayouts = {
  default: "grid min-w-0 gap-2",
  row: "grid min-w-0",
  card: "grid min-w-0 grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] gap-2.5",
} as const

export interface RadioGroupProps extends ComponentProps<typeof RadioGroupPrimitive.Root> {
  variant?: RadioGroupVariant
}

function RadioGroup({ className, variant = "default", ...props }: RadioGroupProps) {
  const { labelId, id: _id, ...field } = useFieldControl(props)
  return (
    <VariantContext value={variant}>
      <RadioGroupPrimitive.Root
        data-slot="radio-group"
        data-variant={variant}
        aria-labelledby={props["aria-label"] ? undefined : labelId}
        {...props}
        {...field}
        className={cn(groupLayouts[variant], className)}
      />
    </VariantContext>
  )
}

export interface RadioGroupItemProps extends Omit<ComponentProps<typeof RadioGroupPrimitive.Item>, "children"> {
  label: ReactNode
  description?: ReactNode
  icon?: ReactNode
  meta?: ReactNode
  end?: ReactNode
}

const ring = cn(
  "size-4 shrink-0 rounded-full inset-ring-[1.5px] inset-ring-control transition-shadow duration-150",
  "group-data-[state=checked]/radio:inset-ring-[5px] group-data-[state=checked]/radio:inset-ring-primary group-aria-invalid/radio:inset-ring-danger",
)

function RadioGroupItem({ label, description, icon, meta, end, className, id, ...props }: RadioGroupItemProps) {
  const variant = use(VariantContext)
  const base = useId()
  const itemId = id ?? `${base}-item`
  const labelId = `${base}-label`
  const descriptionId = description ? `${base}-description` : undefined
  const title = typeof label === "string" ? label : undefined

  if (variant === "row") {
    return (
      <RadioGroupPrimitive.Item
        data-slot="radio-group-item"
        data-variant="row"
        id={itemId}
        aria-labelledby={labelId}
        aria-describedby={descriptionId}
        {...props}
        className={cn(
          "group/radio grid min-h-12 w-full min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2.5 px-2.5 py-1.5 text-start not-first:border-t not-first:border-border",
          "not-disabled:hover:bg-hover focus-visible:-outline-offset-2 disabled:opacity-45",
          icon ? "grid-cols-[auto_minmax(0,1fr)_auto]" : undefined,
          className,
        )}
      >
        {icon && (
          <span data-slot="radio-group-icon" className="flex shrink-0 items-center [&_svg]:size-4">
            {icon}
          </span>
        )}
        <span className="grid min-w-0">
          <span id={labelId} dir="auto" title={title} className="min-w-0 truncate text-sm font-medium">
            {label}
          </span>
          {description && (
            <span id={descriptionId} dir="auto" className="min-w-0 truncate text-xs text-muted-foreground">
              {description}
            </span>
          )}
        </span>
        {end ? (
          <span data-slot="radio-group-end" className="flex max-w-40 min-w-0 shrink-0 items-center justify-end">
            {end}
          </span>
        ) : (
          <span data-slot="radio-group-indicator" aria-hidden className={ring} />
        )}
      </RadioGroupPrimitive.Item>
    )
  }

  if (variant === "card") {
    return (
      <RadioGroupPrimitive.Item
        data-slot="radio-group-item"
        data-variant="card"
        id={itemId}
        aria-labelledby={labelId}
        aria-describedby={descriptionId}
        {...props}
        className={cn(
          "group/radio grid min-w-0 content-start gap-1.5 rounded-2xl bg-surface p-3 text-start shadow-raise transition-shadow duration-150",
          "data-[state=checked]:ring-2 data-[state=checked]:ring-primary aria-invalid:inset-ring aria-invalid:inset-ring-danger disabled:opacity-45",
          className,
        )}
      >
        <span className="flex min-w-0 items-center gap-2">
          {icon && (
            <span data-slot="radio-group-icon" className="flex shrink-0 items-center [&_svg]:size-4">
              {icon}
            </span>
          )}
          <span id={labelId} dir="auto" title={title} className="min-w-0 flex-1 truncate text-sm font-semibold">
            {label}
          </span>
          {end ? (
            <span data-slot="radio-group-end" className="flex max-w-30 min-w-0 shrink-0 items-center justify-end">
              {end}
            </span>
          ) : (
            <span data-slot="radio-group-indicator" aria-hidden className={ring} />
          )}
        </span>
        {description && (
          <span id={descriptionId} dir="auto" className="min-w-0 truncate text-2xs text-muted-foreground">
            {description}
          </span>
        )}
        {meta && (
          <span data-slot="radio-group-meta" className="flex min-w-0 flex-wrap gap-1 text-label">
            {meta}
          </span>
        )}
      </RadioGroupPrimitive.Item>
    )
  }

  return (
    <div
      data-slot="radio-group-item"
      className={cn("flex min-w-0 items-start gap-2.5 has-disabled:opacity-45", className)}
    >
      <RadioGroupPrimitive.Item
        id={itemId}
        aria-describedby={descriptionId}
        {...props}
        className={cn(
          "relative mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border border-control bg-surface before:absolute before:-inset-1",
          "data-[state=checked]:border-primary data-[state=checked]:bg-primary aria-invalid:border-danger",
        )}
      >
        <RadioGroupPrimitive.Indicator
          data-slot="radio-indicator"
          className="size-1.5 rounded-full bg-primary-foreground"
        />
      </RadioGroupPrimitive.Item>
      <div className="grid min-w-0 gap-0.5">
        <label htmlFor={itemId} className="min-w-0 text-sm [overflow-wrap:anywhere]">
          {label}
        </label>
        {description && (
          <p id={descriptionId} className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {description}
          </p>
        )}
      </div>
    </div>
  )
}

export { RadioGroup, RadioGroupItem }
