import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { Field } from "./field"
import { SegmentedControl, SegmentedControlItem } from "./segmented-control"
import { Switch } from "./switch"

export interface InspectorGroupProps extends Omit<ComponentProps<"section">, "title"> {
  title?: ReactNode
  action?: ReactNode
}

function InspectorGroup({ title, action, className, children, ...props }: InspectorGroupProps) {
  const titleId = useId()
  return (
    <section
      data-slot="inspector-group"
      aria-labelledby={title ? titleId : undefined}
      className={cn("grid min-w-0 gap-1.5 px-4.5 pt-3.5 first:pt-4.5 last:pb-4", className)}
      {...props}
    >
      {(title || action) && (
        <div data-slot="inspector-group-title" className="mx-1 flex min-h-5 min-w-0 items-center gap-2">
          {title && (
            <h2 id={titleId} className="min-w-0 flex-1 truncate text-label font-semibold text-muted-foreground">
              {title}
            </h2>
          )}
          {action}
        </div>
      )}
      {children}
    </section>
  )
}

export interface KeyValueListProps extends ComponentProps<"dl"> {
  /** `plain` has lines instead of a box, taller rows and values that wrap. */
  look?: "box" | "plain"
}

const listLooks = {
  box: "rounded-lg border border-border bg-surface",
  plain:
    "border-y border-border [&>[data-slot=key-value-row]]:min-h-11 [&>[data-slot=key-value-row]]:gap-4 [&>[data-slot=key-value-row]]:px-0 [&>[data-slot=key-value-row]]:py-2 [&>[data-slot=key-value-row]>dt]:shrink-0 [&>[data-slot=key-value-row]>dd]:shrink [&>[data-slot=key-value-row]>dd]:whitespace-normal [&>[data-slot=key-value-row]>dd]:[overflow-wrap:anywhere]",
} as const

function KeyValueList({ look = "box", className, ...props }: KeyValueListProps) {
  return (
    <dl
      data-slot="key-value-list"
      data-rows={look}
      className={cn("grid min-w-0 empty:hidden", listLooks[look], className)}
      {...props}
    />
  )
}

function InspectorBox({ className, ...props }: ComponentProps<"div">) {
  return (
    <div
      data-slot="inspector-box"
      className={cn(
        "grid min-w-0 rounded-lg border border-border bg-surface empty:hidden *:min-h-8.5 *:px-2.5 *:py-2 *:not-first:border-t *:not-first:border-border",
        className,
      )}
      {...props}
    />
  )
}

export interface KeyValueRowProps extends Omit<ComponentProps<"div">, "children"> {
  label: ReactNode
  value: ReactNode
  mono?: boolean
}

function KeyValueRow({ label, value, mono = false, className, ...props }: KeyValueRowProps) {
  return (
    <div
      data-slot="key-value-row"
      className={cn(
        "flex min-h-8.5 min-w-0 items-center justify-between gap-2.5 px-2.5 py-1 text-sm not-first:border-t not-first:border-border",
        className,
      )}
      {...props}
    >
      <dt className="min-w-0 truncate text-muted-foreground" title={typeof label === "string" ? label : undefined}>
        {label}
      </dt>
      <dd
        className={cn("min-w-6 shrink-[100] truncate text-end", mono && "font-mono text-xs")}
        dir="auto"
        title={typeof value === "string" ? value : undefined}
      >
        {value}
      </dd>
    </div>
  )
}

export interface SwitchRowProps extends Omit<ComponentProps<typeof Switch>, "children"> {
  label: ReactNode
  description?: ReactNode
}

function SwitchRow({ label, description, className, ...props }: SwitchRowProps) {
  return (
    <Field data-slot="switch-row" layout="row" label={label} description={description} className={className}>
      <Switch {...props} />
    </Field>
  )
}

export interface SegmentedRowProps extends Omit<ComponentProps<typeof SegmentedControl>, "children"> {
  label: ReactNode
  description?: ReactNode
  options: readonly { value: string; label: string; disabled?: boolean }[]
}

function SegmentedRow({ label, description, options, className, ...props }: SegmentedRowProps) {
  return (
    <Field data-slot="segmented-row" label={label} description={description} className={className}>
      <SegmentedControl className="w-full" {...props}>
        {options.map((option) => (
          <SegmentedControlItem key={option.value} value={option.value} disabled={option.disabled}>
            {option.label}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    </Field>
  )
}

export { InspectorBox, InspectorGroup, KeyValueList, KeyValueRow, SegmentedRow, SwitchRow }
