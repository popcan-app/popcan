import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { useFieldControl } from "../field"
import { TaskKindIcon, type TaskKind } from "./task-kind"

export interface KindPickerLabels {
  labels: Record<TaskKind, string>
}

export const kindPickerLabels: KindPickerLabels = {
  labels: { script: "Script", agent: "AI agent" },
}

const kinds: readonly TaskKind[] = ["script", "agent"]

export interface KindPickerProps extends Omit<
  ComponentProps<typeof RadioGroupPrimitive.Root>,
  "value" | "defaultValue" | "onValueChange" | "children" | "orientation"
> {
  value?: TaskKind
  defaultValue?: TaskKind
  onValueChange?: (kind: TaskKind) => void
  labels?: Partial<Record<TaskKind, string>>
  descriptions?: Partial<Record<TaskKind, ReactNode>>
  disabledKinds?: readonly TaskKind[]
}

function isKind(value: string): value is TaskKind {
  return value === "script" || value === "agent"
}

function KindPicker({
  value,
  defaultValue,
  onValueChange,
  labels,
  descriptions,
  disabledKinds,
  className,
  ...props
}: KindPickerProps) {
  const base = useId()
  const { labelId, id: _id, ...field } = useFieldControl(props)
  return (
    <RadioGroupPrimitive.Root
      data-slot="kind-picker"
      aria-labelledby={props["aria-label"] ? undefined : labelId}
      orientation="horizontal"
      value={value}
      defaultValue={defaultValue}
      onValueChange={(next) => {
        if (isKind(next)) onValueChange?.(next)
      }}
      {...props}
      {...field}
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(10rem,100%),1fr))] gap-2", className)}
    >
      {kinds.map((kind) => {
        const label = labels?.[kind] ?? kindPickerLabels.labels[kind]
        const description = descriptions?.[kind]
        const labelIdForKind = `${base}-${kind}-label`
        const descriptionId = description ? `${base}-${kind}-description` : undefined
        return (
          <RadioGroupPrimitive.Item
            key={kind}
            value={kind}
            data-slot="kind-picker-item"
            data-kind={kind}
            disabled={disabledKinds?.includes(kind)}
            aria-labelledby={labelIdForKind}
            aria-describedby={descriptionId}
            className={cn(
              "grid min-w-0 content-start justify-items-start gap-1.5 rounded-xl border border-border bg-surface p-3 text-start shadow-raise outline-hidden",
              "data-[state=checked]:ring-2 data-[state=checked]:ring-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
              "not-disabled:hover:bg-hover disabled:opacity-45 aria-invalid:ring-2 aria-invalid:ring-danger",
            )}
          >
            <TaskKindIcon kind={kind} />
            <span id={labelIdForKind} className="max-w-full min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
              {label}
            </span>
            {description && (
              <span
                id={descriptionId}
                className="max-w-full min-w-0 text-xs leading-snug text-muted-foreground [overflow-wrap:anywhere]"
              >
                {description}
              </span>
            )}
          </RadioGroupPrimitive.Item>
        )
      })}
    </RadioGroupPrimitive.Root>
  )
}

export { KindPicker }
