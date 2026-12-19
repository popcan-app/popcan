import { CircleAlert } from "lucide-react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useId, useState, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { capLeading } from "../activity/activity-format"
import { displayText, uniqueBy } from "./inbox-format"

export interface PromptOption {
  value: string
  label: string
  description?: string
  mono?: boolean
  icon?: ReactNode
}

export type PromptAnswer = { kind: "option"; value: string } | { kind: "custom"; text: string }

export type PromptChoice = { kind: "option"; value: string } | { kind: "custom" } | null

const customKey = "custom"

function toRadio(choice: PromptChoice): string {
  if (!choice) return ""
  return choice.kind === "custom" ? customKey : `option:${choice.value}`
}

function fromRadio(radio: string): PromptChoice {
  if (radio === customKey) return { kind: "custom" }
  if (radio.startsWith("option:")) return { kind: "option", value: radio.slice(7) }
  return null
}

export type OptionPromptVariant = "choose" | "instant"

export interface OptionPromptLabels {
  customLabel: string
  submitLabel: string
  hiddenLabel: (count: number) => string
}

export const optionPromptLabels: OptionPromptLabels = {
  customLabel: "Other answer",
  submitLabel: "Send answer",
  hiddenLabel: (count) => (count === 1 ? "1 more option is not shown" : `${count} more options are not shown`),
}

export interface OptionPromptProps extends Omit<ComponentProps<"form">, "onSubmit" | "children"> {
  label: string
  variant?: OptionPromptVariant
  options: readonly PromptOption[]
  maxOptions?: number
  choice?: PromptChoice
  defaultChoice?: PromptChoice
  onChoiceChange?: (choice: PromptChoice) => void
  allowCustom?: boolean
  customLabel?: string
  customPlaceholder?: string
  customMaxLength?: number
  onSubmit: (answer: PromptAnswer) => void
  submitLabel?: string
  submitting?: boolean
  disabled?: boolean
  disabledReason?: ReactNode
  error?: ReactNode
  hiddenLabel?: (hidden: number) => string
}

function optionKey(option: PromptOption) {
  return option.value
}

function OptionPrompt({
  label,
  variant = "choose",
  options,
  maxOptions = 12,
  choice,
  defaultChoice = null,
  onChoiceChange,
  allowCustom = false,
  customLabel = optionPromptLabels.customLabel,
  customPlaceholder,
  customMaxLength = 500,
  onSubmit,
  submitLabel = optionPromptLabels.submitLabel,
  submitting = false,
  disabled = false,
  disabledReason,
  error,
  hiddenLabel = optionPromptLabels.hiddenLabel,
  className,
  ...props
}: OptionPromptProps) {
  const base = useId()
  const ids = { custom: `${base}-custom`, error: `${base}-error`, reason: `${base}-reason` }
  const [current, setCurrent] = useControllable<PromptChoice>(choice, defaultChoice, onChoiceChange)
  const [customText, setCustomText] = useState("")
  const { shown, hidden } = capLeading(uniqueBy(options, optionKey), maxOptions, 12)
  const trimmed = customText.trim()
  const ready = current?.kind === "option" || (current?.kind === "custom" && trimmed !== "")
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const showReason = disabled && Boolean(disabledReason)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (disabled || submitting || !current) return
    if (current.kind === "option") onSubmit({ kind: "option", value: current.value })
    else if (trimmed !== "") onSubmit({ kind: "custom", text: trimmed })
  }

  const card =
    "relative flex min-h-10 min-w-0 items-start gap-2.5 rounded-lg bg-surface px-3 py-2 text-start shadow-raise inset-ring inset-ring-border outline-hidden focus-visible:ring-3 focus-visible:ring-ring/40 data-[state=checked]:bg-primary-soft data-[state=checked]:inset-ring-2 data-[state=checked]:inset-ring-primary disabled:opacity-45 not-disabled:hover:bg-hover data-[state=checked]:not-disabled:hover:bg-primary-soft"

  if (variant === "instant") {
    return (
      <form
        data-slot="option-prompt"
        data-variant="instant"
        aria-busy={submitting || undefined}
        onSubmit={(event) => event.preventDefault()}
        className={cn("grid min-w-0 gap-2", className)}
        {...props}
      >
        <div
          role="group"
          data-slot="option-prompt-options"
          aria-label={label}
          aria-describedby={
            [hasError ? ids.error : null, showReason ? ids.reason : null].filter(Boolean).join(" ") || undefined
          }
          className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(10rem,100%),1fr))] gap-2"
        >
          {shown.map((option) => {
            const text = displayText(option.label, 200).text
            const description = option.description ? displayText(option.description, 400).text : ""
            return (
              <button
                key={option.value}
                type="button"
                data-slot="option-prompt-option"
                disabled={disabled || submitting}
                onClick={() => onSubmit({ kind: "option", value: option.value })}
                className="squircle relative flex min-h-10 min-w-0 items-center gap-2 rounded-xl bg-surface px-3 py-2.5 text-start shadow-raise inset-ring inset-ring-border outline-hidden focus-visible:ring-3 focus-visible:ring-ring/40 disabled:opacity-45 not-disabled:hover:bg-hover [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-muted-foreground"
              >
                {option.icon}
                <span className="grid min-w-0 gap-0.5">
                  <span className={cn("min-w-0 truncate text-sm", option.mono && "font-mono")} title={text} dir="auto">
                    {text}
                  </span>
                  {description && (
                    <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                      {description}
                    </span>
                  )}
                </span>
              </button>
            )
          })}
        </div>
        {hidden > 0 && (
          <p data-slot="option-prompt-hidden" className="min-w-0 text-xs text-muted-foreground tabular-nums">
            {hiddenLabel(hidden)}
          </p>
        )}
        <div aria-live="polite" className="empty:hidden">
          {hasError && (
            <p
              id={ids.error}
              data-slot="option-prompt-error"
              className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere]"
            >
              <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
              <span className="min-w-0">{error}</span>
            </p>
          )}
        </div>
        {showReason && (
          <p
            id={ids.reason}
            data-slot="option-prompt-reason"
            className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
          >
            {disabledReason}
          </p>
        )}
      </form>
    )
  }

  return (
    <form
      data-slot="option-prompt"
      aria-busy={submitting || undefined}
      onSubmit={submit}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <RadioGroupPrimitive.Root
        data-slot="option-prompt-options"
        aria-label={label}
        aria-describedby={
          [hasError ? ids.error : null, showReason ? ids.reason : null].filter(Boolean).join(" ") || undefined
        }
        aria-invalid={hasError || undefined}
        value={toRadio(current)}
        onValueChange={(radio) => setCurrent(fromRadio(radio))}
        disabled={disabled}
        className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(10rem,100%),1fr))] gap-2"
      >
        {shown.map((option) => {
          const text = displayText(option.label, 200).text
          const description = option.description ? displayText(option.description, 400).text : ""
          return (
            <RadioGroupPrimitive.Item
              key={option.value}
              value={`option:${option.value}`}
              data-slot="option-prompt-option"
              className={card}
            >
              <span
                aria-hidden
                className="mt-0.5 grid size-4 shrink-0 place-items-center rounded-full bg-surface inset-ring inset-ring-input in-data-[state=checked]:bg-primary in-data-[state=checked]:inset-ring-primary"
              >
                <RadioGroupPrimitive.Indicator
                  data-slot="option-prompt-indicator"
                  className="size-1.5 rounded-full bg-primary-foreground"
                />
              </span>
              <span className="grid min-w-0 gap-0.5">
                <span
                  className={cn("min-w-0 text-sm font-medium [overflow-wrap:anywhere]", option.mono && "font-mono")}
                  dir="auto"
                >
                  {text}
                </span>
                {description && (
                  <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                    {description}
                  </span>
                )}
              </span>
            </RadioGroupPrimitive.Item>
          )
        })}
        {allowCustom && (
          <RadioGroupPrimitive.Item value={customKey} data-slot="option-prompt-custom-option" className={card}>
            <span
              aria-hidden
              className="mt-0.5 grid size-4 shrink-0 place-items-center rounded-full bg-surface inset-ring inset-ring-input in-data-[state=checked]:bg-primary in-data-[state=checked]:inset-ring-primary"
            >
              <RadioGroupPrimitive.Indicator
                data-slot="option-prompt-indicator"
                className="size-1.5 rounded-full bg-primary-foreground"
              />
            </span>
            <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">{customLabel}</span>
          </RadioGroupPrimitive.Item>
        )}
      </RadioGroupPrimitive.Root>
      {hidden > 0 && (
        <p data-slot="option-prompt-hidden" className="min-w-0 text-xs text-muted-foreground tabular-nums">
          {hiddenLabel(hidden)}
        </p>
      )}
      {allowCustom && current?.kind === "custom" && (
        <span
          data-slot="option-prompt-custom"
          className="flex min-h-7 min-w-0 items-center rounded-md bg-surface text-sm inset-ring inset-ring-input focus-within:inset-ring-ring focus-within:ring-3 focus-within:ring-ring/25"
        >
          <input
            id={ids.custom}
            aria-label={customLabel}
            dir="auto"
            value={customText}
            maxLength={customMaxLength}
            placeholder={customPlaceholder}
            disabled={disabled}
            onChange={(event) => setCustomText(event.target.value)}
            className="min-h-7 min-w-0 flex-1 self-stretch bg-transparent px-2.5 outline-hidden placeholder:text-muted-foreground"
          />
        </span>
      )}
      <div aria-live="polite" className="empty:hidden">
        {hasError && (
          <p
            id={ids.error}
            data-slot="option-prompt-error"
            className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Button
          type="submit"
          data-slot="option-prompt-submit"
          variant="agent"
          loading={submitting}
          disabled={disabled || !ready}
          aria-describedby={showReason ? ids.reason : undefined}
        >
          {submitLabel}
        </Button>
        {showReason && (
          <p
            id={ids.reason}
            data-slot="option-prompt-reason"
            className="min-w-0 flex-1 text-xs text-muted-foreground [overflow-wrap:anywhere]"
          >
            {disabledReason}
          </p>
        )}
      </div>
    </form>
  )
}

export { OptionPrompt }
