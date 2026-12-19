import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { useControllable } from "../../lib/use-controllable"
import { Field } from "../field"
import { Input } from "../input"
import {
  amountInputMaxLength,
  defaultAmountLimits,
  formatMinor,
  parseAmount,
  type AmountError,
  type AmountLimits,
  type AmountParse,
} from "./engagement-format"

export type SupportSelection = { kind: "preset"; amount: number } | { kind: "custom"; text: string }

export const maxPresetAmounts = 8

export function selectionAmount(selection: SupportSelection, limits: AmountLimits = defaultAmountLimits): AmountParse {
  if (selection.kind === "custom") return parseAmount(selection.text, limits)
  if (!Number.isSafeInteger(selection.amount) || selection.amount <= 0) return { ok: false, error: "invalid" }
  return { ok: true, amount: selection.amount }
}

export interface SupportAmountsLabels {
  tooSmall: (min: string) => string
  tooLarge: (max: string) => string
  empty: string
  invalid: string
}

export const supportAmountsLabels: SupportAmountsLabels = {
  tooSmall: (min) => `At least ${min}`,
  tooLarge: (max) => `At most ${max}`,
  empty: "Enter an amount",
  invalid: "Use digits and one decimal point",
}

export function defaultAmountError(
  error: AmountError,
  limits: AmountLimits,
  format: (minor: number) => string,
  labels: SupportAmountsLabels = supportAmountsLabels,
): string {
  if (error === "too-small") return labels.tooSmall(format(limits.min))
  if (error === "too-large") return labels.tooLarge(format(limits.max))
  return error === "empty" ? labels.empty : labels.invalid
}

function presetValue(amount: number): string {
  return String(amount)
}

export interface SupportAmountsProps extends Omit<
  ComponentProps<"div">,
  "children" | "defaultValue" | "onChange" | "dir"
> {
  amounts: readonly number[]
  value?: SupportSelection
  defaultValue?: SupportSelection
  onValueChange?: (next: SupportSelection) => void
  label: string
  customLabel: string
  customPlaceholder?: string
  periodText?: string
  currencySymbol?: string
  limits?: AmountLimits
  format?: (minor: number) => string
  errorFor?: (error: AmountError, limits: AmountLimits) => string
  labels?: Partial<SupportAmountsLabels>
  disabled?: boolean
}

function SupportAmounts({
  amounts,
  value,
  defaultValue,
  onValueChange,
  label,
  customLabel,
  customPlaceholder,
  periodText,
  currencySymbol = "€",
  limits = defaultAmountLimits,
  format = formatMinor,
  errorFor,
  labels,
  disabled = false,
  className,
  ...props
}: SupportAmountsProps) {
  const presets = amounts.filter((amount) => Number.isSafeInteger(amount) && amount > 0).slice(0, maxPresetAmounts)
  const first = presets[0]
  const fallback: SupportSelection =
    first === undefined ? { kind: "custom", text: "" } : { kind: "preset", amount: first }
  const [selection, setSelection] = useControllable(value, defaultValue ?? fallback, onValueChange)
  const customText = selection.kind === "custom" ? selection.text : ""
  const parsed = selection.kind === "custom" && customText.trim() !== "" ? parseAmount(customText, limits) : undefined
  const error =
    parsed && !parsed.ok
      ? errorFor
        ? errorFor(parsed.error, limits)
        : defaultAmountError(parsed.error, limits, format, { ...supportAmountsLabels, ...labels })
      : undefined
  const checked = selection.kind === "preset" ? presetValue(selection.amount) : ""

  return (
    <div data-slot="support-amounts" className={cn("grid min-w-0 gap-3", className)} {...props}>
      {presets.length > 0 && (
        <RadioGroupPrimitive.Root
          data-slot="support-amounts-presets"
          aria-label={label}
          value={checked}
          disabled={disabled}
          onValueChange={(next) => {
            const amount = presets.find((preset) => presetValue(preset) === next)
            if (amount !== undefined) setSelection({ kind: "preset", amount })
          }}
          className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(4.5rem,100%),1fr))] gap-1.5"
        >
          {presets.map((amount) => (
            <RadioGroupPrimitive.Item
              key={amount}
              value={presetValue(amount)}
              data-slot="support-amounts-option"
              className={cn(
                "squircle grid min-h-14 min-w-0 content-center justify-items-center gap-px rounded-lg bg-surface px-1 py-2.5 shadow-raise",
                "not-disabled:hover:bg-[color-mix(in_oklab,var(--color-brand)_4%,var(--color-surface))] disabled:opacity-45",
                "data-[state=checked]:bg-[color-mix(in_oklab,var(--color-brand)_8%,var(--color-surface))] data-[state=checked]:ring-2 data-[state=checked]:ring-brand",
                "focus-visible:ring-3 focus-visible:ring-ring/40 focus-visible:outline-hidden",
              )}
            >
              <span
                title={format(amount)}
                className="max-w-full truncate text-lg leading-tight font-semibold tabular-nums"
              >
                {format(amount)}
              </span>
              {periodText && (
                <span dir="auto" title={periodText} className="max-w-full truncate text-2xs text-muted-foreground">
                  {periodText}
                </span>
              )}
            </RadioGroupPrimitive.Item>
          ))}
        </RadioGroupPrimitive.Root>
      )}
      <Field label={customLabel} error={error} disabled={disabled}>
        <Input
          start={currencySymbol}
          inputMode="decimal"
          autoComplete="off"
          maxLength={amountInputMaxLength}
          placeholder={customPlaceholder}
          value={customText}
          onChange={(event) =>
            setSelection({ kind: "custom", text: event.currentTarget.value.slice(0, amountInputMaxLength) })
          }
          className={cn(selection.kind === "custom" && customText !== "" && !error && "inset-ring-brand")}
        />
      </Field>
    </div>
  )
}

export { SupportAmounts }
