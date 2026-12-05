import { CircleAlert, CircleCheck } from "lucide-react"
import { useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { checkPassword, hasProblems, type PasswordProblem, type PasswordValues } from "./settings"

export interface PasswordFormText {
  current: string
  next: string
  nextDescription: (min: number) => string
  confirm: string
  submit: string
  cancel: string
  problems: Record<PasswordProblem, (min: number, max: number) => string>
}

export const defaultPasswordFormText: PasswordFormText = {
  current: "Current password",
  next: "New password",
  nextDescription: (min) => `At least ${min} characters. A long phrase is easier to remember.`,
  confirm: "Repeat the new password",
  submit: "Change password",
  cancel: "Cancel",
  problems: {
    required: () => "Enter a password.",
    short: (min) => `Use at least ${min} characters.`,
    long: (_min, max) => `Use at most ${max} characters.`,
    same: () => "Choose a password different from the current one.",
    mismatch: () => "The passwords do not match.",
  },
}

export interface PasswordFormErrors {
  current?: ReactNode
  form?: ReactNode
}

export interface PasswordFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children"> {
  onSubmit: (values: { current: string; next: string }) => void
  onCancel?: () => void
  requireCurrent?: boolean
  minLength?: number
  maxLength?: number
  pending?: boolean
  errors?: PasswordFormErrors
  success?: ReactNode
  text?: Partial<PasswordFormText>
}

const blank: PasswordValues = { current: "", next: "", confirm: "" }

function PasswordForm({
  onSubmit,
  onCancel,
  requireCurrent = true,
  minLength = 12,
  maxLength = 256,
  pending = false,
  errors,
  success,
  text: overrides,
  className,
  ...props
}: PasswordFormProps) {
  const text = { ...defaultPasswordFormText, ...overrides }
  const [values, setValues] = useState(blank)
  const [attempted, setAttempted] = useState(false)
  const problems = checkPassword(values, { minLength, maxLength, requireCurrent })
  const message = (problem: PasswordProblem | undefined) =>
    attempted && problem ? text.problems[problem](minLength, maxLength) : undefined
  const update = (patch: Partial<PasswordValues>) => setValues({ ...values, ...patch })

  return (
    <form
      data-slot="password-form"
      noValidate
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (pending) return
        setAttempted(true)
        if (!hasProblems(problems)) onSubmit({ current: values.current, next: values.next })
      }}
      {...props}
    >
      <fieldset disabled={pending} className="m-0 grid min-w-0 gap-4 border-0 p-0">
        {requireCurrent && (
          <Field label={text.current} error={errors?.current ?? message(problems.current)} required>
            <Input
              type="password"
              name="current-password"
              autoComplete="current-password"
              dir="ltr"
              maxLength={maxLength * 4}
              value={values.current}
              onChange={(event) => update({ current: event.target.value })}
            />
          </Field>
        )}
        <Field label={text.next} description={text.nextDescription(minLength)} error={message(problems.next)} required>
          <Input
            type="password"
            name="new-password"
            autoComplete="new-password"
            dir="ltr"
            minLength={minLength}
            maxLength={maxLength * 4}
            value={values.next}
            onChange={(event) => update({ next: event.target.value })}
          />
        </Field>
        <Field label={text.confirm} error={message(problems.confirm)} required>
          <Input
            type="password"
            name="confirm-password"
            autoComplete="new-password"
            dir="ltr"
            maxLength={maxLength * 4}
            value={values.confirm}
            onChange={(event) => update({ confirm: event.target.value })}
          />
        </Field>
      </fieldset>
      <div aria-live="polite" className="min-w-0 empty:hidden">
        {errors?.form ? (
          <p
            data-slot="password-form-error"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-danger-soft p-2.5 text-sm text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0">{errors.form}</span>
          </p>
        ) : (
          success && (
            <p
              data-slot="password-form-success"
              className="flex min-w-0 items-start gap-1.5 rounded-lg bg-ok-soft p-2.5 text-sm text-ok [overflow-wrap:anywhere]"
            >
              <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0" />
              <span className="min-w-0">{success}</span>
            </p>
          )
        )}
      </div>
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        {onCancel && (
          <Button variant="ghost" disabled={pending} onClick={onCancel}>
            {text.cancel}
          </Button>
        )}
        <Button type="submit" variant="primary" loading={pending}>
          {text.submit}
        </Button>
      </div>
    </form>
  )
}

export { PasswordForm }
