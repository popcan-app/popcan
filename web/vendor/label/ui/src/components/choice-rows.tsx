import { Check } from "lucide-react"
import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { useFieldControl } from "./field"

export interface ChoiceRow {
  value: string
  label: ReactNode
  /** What it means, under the label. */
  note?: ReactNode
  /** A few muted words at the end of the row; on a narrow screen under the label. */
  mark?: ReactNode
}

export interface ChoiceRowsProps {
  options: readonly ChoiceRow[]
  /** The chosen values: one at most without `several`. */
  values: readonly string[]
  onPick: (value: string) => void
  /** Boxes instead of circles. */
  several?: boolean
  disabled?: boolean
  "aria-label"?: string
  className?: string
}

const steps: Readonly<Record<string, number>> = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }

/** Answers as rows, shown whole. Arrows only move the focus; a press, Space or Enter chooses, so a choice may act at once. */
function ChoiceRows({
  options,
  values,
  onPick,
  several = false,
  disabled: off,
  "aria-label": label,
  className,
}: ChoiceRowsProps) {
  const base = useId()
  const root = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState<string>()
  const { labelId, id, disabled, required, ...field } = useFieldControl({ disabled: off })
  const has = (value: string | undefined) => options.some((o) => o.value === value)
  const chosen = options.find((o) => values.includes(o.value))?.value
  const stop = has(at) ? at : (chosen ?? options[0]?.value)

  const move = (event: KeyboardEvent<HTMLDivElement>) => {
    const rows = [...(root.current?.querySelectorAll<HTMLElement>('[data-slot="choice-row"]') ?? [])]
    const now = rows.findIndex((row) => row === event.target)
    const step = steps[event.key]
    const next =
      event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 : step === undefined ? undefined : now + step
    if (now < 0 || next === undefined) return
    event.preventDefault()
    rows[(next + rows.length) % rows.length]?.focus()
  }

  return (
    <div
      ref={root}
      id={id}
      data-slot="choice-rows"
      role={several ? "group" : "radiogroup"}
      aria-label={label}
      aria-labelledby={label ? undefined : labelId}
      aria-disabled={disabled || undefined}
      {...(several ? {} : { "aria-required": required || undefined })}
      {...field}
      onKeyDown={move}
      className={cn("grid min-w-0 border-y border-border", className)}
    >
      {options.map((option, i) => {
        const on = values.includes(option.value)
        const ids = { label: `${base}-${i}-l`, mark: `${base}-${i}-m`, note: `${base}-${i}-n` }
        return (
          <button
            key={option.value}
            type="button"
            data-slot="choice-row"
            role={several ? "checkbox" : "radio"}
            aria-checked={on}
            aria-disabled={disabled || undefined}
            aria-labelledby={ids.label}
            aria-describedby={[option.mark && ids.mark, option.note && ids.note].filter(Boolean).join(" ") || undefined}
            tabIndex={several || option.value === stop ? 0 : -1}
            onFocus={() => setAt(option.value)}
            onClick={() => !disabled && onPick(option.value)}
            className={cn(
              "grid min-h-11 w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] content-center items-start gap-x-2.5 px-2 py-2.5 text-start",
              "not-first:border-t not-first:border-border not-aria-disabled:hover:bg-hover focus-visible:-outline-offset-2 aria-checked:bg-hover aria-disabled:opacity-45",
            )}
          >
            <span
              aria-hidden
              data-slot="choice-row-indicator"
              className={cn(
                "col-start-1 row-start-1 mt-0.5 grid size-4 place-items-center inset-ring-[1.5px] inset-ring-control",
                several ? "rounded-xs" : "rounded-full",
                on &&
                  (several
                    ? "bg-primary text-primary-foreground inset-ring-primary"
                    : "inset-ring-[5px] inset-ring-primary"),
              )}
            >
              {several && on && <Check strokeWidth={3} className="size-3" />}
            </span>
            <span
              id={ids.label}
              dir="auto"
              className="col-start-2 row-start-1 min-w-0 text-sm font-medium [overflow-wrap:anywhere]"
            >
              {option.label}
            </span>
            {option.mark && (
              <span
                id={ids.mark}
                className="min-w-0 text-xs text-muted-foreground max-md:col-start-2 max-md:row-start-2 md:col-start-3 md:row-start-1 md:mt-0.5"
              >
                {option.mark}
              </span>
            )}
            {option.note && (
              <span
                id={ids.note}
                dir="auto"
                className="col-start-2 row-start-3 min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
              >
                {option.note}
              </span>
            )}
          </button>
        )
      })}
    </div>
  )
}

export { ChoiceRows }
