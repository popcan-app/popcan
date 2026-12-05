import { CircleAlert } from "lucide-react"
import { useId, useMemo, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { useControllable } from "../../lib/use-controllable"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Switch } from "../switch"
import { Textarea } from "../textarea"
import {
  actionOutput,
  boundedFields,
  initialActionValues,
  type ActionField,
  type ActionOutput,
  type ActionValue,
  type ActionValues,
} from "./action-form-values"

export interface ActionFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children" | "defaultValue"> {
  fields: readonly ActionField[]
  values?: ActionValues
  defaultValues?: ActionValues
  onValuesChange?: (values: ActionValues) => void
  errors?: Readonly<Record<string, string>>
  formError?: ReactNode
  onSubmit: (output: ActionOutput, values: ActionValues) => void
  onCancel?: () => void
  submitLabel?: string
  cancelLabel?: string
  submitting?: boolean
  disabled?: boolean
  disabledReason?: string
}

export interface ActionFormLabels {
  submitLabel: string
  cancelLabel: string
}

export const actionFormLabels: ActionFormLabels = {
  submitLabel: "Run",
  cancelLabel: "Cancel",
}

const noErrors: Readonly<Record<string, string>> = {}

function ActionForm({
  fields,
  values,
  defaultValues,
  onValuesChange,
  errors = noErrors,
  formError,
  onSubmit,
  onCancel,
  submitLabel = actionFormLabels.submitLabel,
  cancelLabel = actionFormLabels.cancelLabel,
  submitting = false,
  disabled = false,
  disabledReason,
  className,
  ...props
}: ActionFormProps) {
  const reasonId = useId()
  const shownFields = useMemo(() => boundedFields(fields), [fields])
  const initial = useMemo(() => initialActionValues(shownFields, defaultValues), [shownFields, defaultValues])
  const [rawCurrent, setCurrent] = useControllable(values, initial, onValuesChange)
  const current = useMemo(() => initialActionValues(shownFields, rawCurrent), [shownFields, rawCurrent])
  const locked = disabled || submitting
  const hasFormError = formError !== undefined && formError !== null && formError !== false && formError !== ""

  const change = (name: string, value: ActionValue) => setCurrent({ ...current, [name]: value })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (locked) return
    onSubmit(actionOutput(shownFields, current), current)
  }

  return (
    <form
      data-slot="action-form"
      noValidate
      aria-busy={submitting || undefined}
      onSubmit={submit}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      {shownFields.map((field) => {
        const error = Object.hasOwn(errors, field.name) ? errors[field.name] : undefined
        const fieldDisabled = locked || field.disabled
        const value = current[field.name]
        if (field.kind === "switch") {
          return (
            <Field
              key={field.name}
              layout="row"
              label={field.label}
              description={field.description}
              error={error}
              disabled={fieldDisabled}
              required={field.required}
            >
              <Switch
                name={field.name}
                checked={value === true}
                onCheckedChange={(checked) => change(field.name, checked)}
              />
            </Field>
          )
        }
        if (field.kind === "select") {
          return (
            <Field
              key={field.name}
              label={field.label}
              description={field.description}
              error={error}
              disabled={fieldDisabled}
              required={field.required}
            >
              <SegmentedControl
                name={field.name}
                value={typeof value === "string" ? value : ""}
                onValueChange={(next) => change(field.name, next)}
                className="w-full"
              >
                {field.options.map((option) => (
                  <SegmentedControlItem key={option.value} value={option.value} title={option.label}>
                    {option.label}
                  </SegmentedControlItem>
                ))}
              </SegmentedControl>
            </Field>
          )
        }
        const text = typeof value === "string" ? value : ""
        return (
          <Field
            key={field.name}
            label={field.label}
            description={field.description}
            error={error}
            disabled={fieldDisabled}
            required={field.required}
          >
            {field.kind === "number" ? (
              <Input
                name={field.name}
                inputMode="decimal"
                type="text"
                value={text}
                maxLength={32}
                onChange={(event) => change(field.name, event.currentTarget.value)}
                end={field.unit}
                className="tabular-nums"
              />
            ) : field.multiline ? (
              <Textarea
                name={field.name}
                value={text}
                placeholder={field.placeholder}
                maxLength={field.maxLength ?? 2000}
                onChange={(event) => change(field.name, event.currentTarget.value)}
              />
            ) : (
              <Input
                name={field.name}
                value={text}
                placeholder={field.placeholder}
                maxLength={field.maxLength ?? 500}
                onChange={(event) => change(field.name, event.currentTarget.value)}
              />
            )}
          </Field>
        )
      })}
      <div aria-live="polite" className="-mt-3 min-w-0 not-empty:mt-0">
        {hasFormError && (
          <p
            data-slot="action-form-error"
            className="flex min-w-0 items-start gap-1.5 text-sm text-danger [overflow-wrap:anywhere] [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0"
          >
            <CircleAlert aria-hidden />
            <span className="min-w-0">{formError}</span>
          </p>
        )}
      </div>
      <div data-slot="action-form-actions" className="flex min-w-0 flex-wrap items-center justify-end gap-2">
        {disabled && disabledReason && (
          <p id={reasonId} className="me-auto min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {disabledReason}
          </p>
        )}
        {onCancel && (
          <Button variant="ghost" onClick={onCancel} disabled={submitting}>
            {cancelLabel}
          </Button>
        )}
        <Button
          type="submit"
          variant="primary"
          loading={submitting}
          disabled={disabled}
          aria-describedby={disabled && disabledReason ? reasonId : undefined}
        >
          {submitLabel}
        </Button>
      </div>
    </form>
  )
}

export { ActionForm }
