import { CircleAlert, CircleCheck, LoaderCircle } from "lucide-react"
import { useState, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { Select, SelectContent, SelectItem, SelectTrigger } from "../select"
import { Switch } from "../switch"
import { parseBudget, parseSecretRef, type SecretRefError } from "./settings"

export interface AiProviderValues {
  provider: string
  keyRef: string
  model: string
  isDefault: boolean
  dailyBudget: string
  monthlyBudget: string
}

export interface AiProviderOption {
  value: string
  label: string
  description?: string
  disabled?: boolean
}

export type AiProviderTest =
  | { status: "idle" }
  | { status: "testing" }
  | { status: "ok"; message?: ReactNode }
  | { status: "error"; message?: ReactNode }

export interface AiProviderErrors {
  provider?: ReactNode
  keyRef?: ReactNode
  model?: ReactNode
  form?: ReactNode
}

export interface AiProviderText {
  provider: string
  keyRef: string
  keyRefDescription: string
  keyRefPlaceholder: string
  keyRefErrors: Record<SecretRefError, string>
  model: string
  modelPlaceholder: string
  isDefault: string
  isDefaultDescription: string
  dailyBudget: string
  monthlyBudget: string
  budgetDescription: string
  budgetInvalid: string
  test: string
  testing: string
  testOk: string
  testError: string
  submit: string
  cancel: string
}

export const defaultAiProviderText: AiProviderText = {
  provider: "Provider",
  keyRef: "API key reference",
  keyRefDescription:
    "Where the server reads the key: env:NAME for a variable or file:/path for a file. The key itself never enters this page.",
  keyRefPlaceholder: "env:PROVIDER_API_KEY",
  keyRefErrors: {
    empty: "Enter where the key lives.",
    "too-long": "This reference is too long.",
    control: "Remove invisible or control characters.",
    "no-scheme": "Start with env: or file:. Never paste the key itself.",
    "unknown-scheme": "Only env: and file: references are supported.",
    "env-name": "Use letters, digits and underscores, not starting with a digit.",
    "file-path": "Use an absolute path to a file, such as file:/run/secrets/key.",
    "file-traversal": "The path may not contain “..”.",
  },
  model: "Model",
  modelPlaceholder: "Choose a model",
  isDefault: "Default provider",
  isDefaultDescription: "Chats and tasks use it unless they pick another.",
  dailyBudget: "Daily budget",
  monthlyBudget: "Monthly budget",
  budgetDescription: "Leave empty for no limit. AI tasks pause at the limit.",
  budgetInvalid: "Enter an amount such as 2 or 2.50.",
  test: "Test connection",
  testing: "Testing…",
  testOk: "The provider answered.",
  testError: "The provider did not answer.",
  submit: "Save",
  cancel: "Cancel",
}

export function emptyAiProvider(providers: readonly AiProviderOption[]): AiProviderValues {
  return {
    provider: providers.find((option) => !option.disabled)?.value ?? "",
    keyRef: "",
    model: "",
    isDefault: false,
    dailyBudget: "",
    monthlyBudget: "",
  }
}

export interface AiProviderFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children" | "defaultValue"> {
  providers: readonly AiProviderOption[]
  models?: readonly AiProviderOption[]
  value?: AiProviderValues
  defaultValue?: AiProviderValues
  onValueChange?: (values: AiProviderValues) => void
  onSubmit: (values: AiProviderValues) => void
  onCancel?: () => void
  onTest?: (values: AiProviderValues) => void
  test?: AiProviderTest
  errors?: AiProviderErrors
  pending?: boolean
  currency?: string
  text?: Partial<AiProviderText>
}

const idle: AiProviderTest = { status: "idle" }
const noModels: readonly AiProviderOption[] = []

function AiProviderForm({
  providers,
  models = noModels,
  value,
  defaultValue,
  onValueChange,
  onSubmit,
  onCancel,
  onTest,
  test = idle,
  errors,
  pending = false,
  currency = "$",
  text: overrides,
  className,
  ...props
}: AiProviderFormProps) {
  const text = { ...defaultAiProviderText, ...overrides }
  const [values, setValues] = useControllable(value, defaultValue ?? emptyAiProvider(providers), onValueChange)
  const [attempted, setAttempted] = useState(false)
  const update = (patch: Partial<AiProviderValues>) => setValues({ ...values, ...patch })

  const keyRef = parseSecretRef(values.keyRef)
  const keyRefProblem = keyRef.ok ? undefined : keyRef.error
  const showKeyRef =
    keyRefProblem && (attempted || keyRefProblem !== "empty") ? text.keyRefErrors[keyRefProblem] : undefined
  const daily = parseBudget(values.dailyBudget)
  const monthly = parseBudget(values.monthlyBudget)
  const valid = keyRef.ok && daily.ok && monthly.ok && values.provider !== ""
  const testing = test.status === "testing"

  return (
    <form
      data-slot="ai-provider-form"
      noValidate
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (pending) return
        setAttempted(true)
        if (valid) onSubmit(values)
      }}
      {...props}
    >
      <fieldset disabled={pending} className="m-0 grid min-w-0 gap-4 border-0 p-0">
        <Field label={text.provider} error={errors?.provider} required>
          <Select value={values.provider} onValueChange={(provider) => update({ provider })}>
            <SelectTrigger />
            <SelectContent>
              {providers.map((option) => (
                <SelectItem
                  key={option.value}
                  value={option.value}
                  description={option.description}
                  disabled={option.disabled}
                >
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={text.keyRef} description={text.keyRefDescription} error={errors?.keyRef ?? showKeyRef} required>
          <Input
            name="keyRef"
            autoComplete="off"
            spellCheck={false}
            autoCapitalize="off"
            maxLength={1024}
            dir="ltr"
            className="font-mono"
            placeholder={text.keyRefPlaceholder}
            value={values.keyRef}
            onChange={(event) => update({ keyRef: event.target.value })}
          />
        </Field>
        <Field label={text.model} error={errors?.model}>
          {models.length > 0 ? (
            <Select value={values.model} onValueChange={(model) => update({ model })}>
              <SelectTrigger placeholder={text.modelPlaceholder} />
              <SelectContent>
                {models.map((option) => (
                  <SelectItem
                    key={option.value}
                    value={option.value}
                    description={option.description}
                    disabled={option.disabled}
                  >
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            <Input
              name="model"
              autoComplete="off"
              spellCheck={false}
              maxLength={128}
              placeholder={text.modelPlaceholder}
              value={values.model}
              onChange={(event) => update({ model: event.target.value })}
            />
          )}
        </Field>
        <div className="grid min-w-0 gap-3 sm:grid-cols-2">
          <Field
            label={text.dailyBudget}
            description={text.budgetDescription}
            error={daily.ok ? undefined : text.budgetInvalid}
          >
            <Input
              name="dailyBudget"
              inputMode="decimal"
              autoComplete="off"
              maxLength={16}
              className="tabular-nums"
              start={currency}
              value={values.dailyBudget}
              onChange={(event) => update({ dailyBudget: event.target.value })}
            />
          </Field>
          <Field
            label={text.monthlyBudget}
            description={text.budgetDescription}
            error={monthly.ok ? undefined : text.budgetInvalid}
          >
            <Input
              name="monthlyBudget"
              inputMode="decimal"
              autoComplete="off"
              maxLength={16}
              className="tabular-nums"
              start={currency}
              value={values.monthlyBudget}
              onChange={(event) => update({ monthlyBudget: event.target.value })}
            />
          </Field>
        </div>
        <Field layout="row" label={text.isDefault} description={text.isDefaultDescription}>
          <Switch name="isDefault" checked={values.isDefault} onCheckedChange={(isDefault) => update({ isDefault })} />
        </Field>
      </fieldset>
      {onTest && (
        <div data-slot="ai-provider-form-test" className="flex min-w-0 flex-wrap items-center gap-2">
          <Button variant="secondary" loading={testing} disabled={pending || !keyRef.ok} onClick={() => onTest(values)}>
            {text.test}
          </Button>
          <p
            data-slot="ai-provider-form-test-result"
            data-status={test.status}
            role="status"
            className={cn(
              "flex min-w-0 flex-1 basis-48 items-start gap-1.5 text-xs [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0",
              test.status === "ok" && "text-ok",
              test.status === "error" && "text-danger",
              test.status === "testing" && "text-muted-foreground",
            )}
          >
            {test.status === "testing" && (
              <>
                <LoaderCircle aria-hidden className="motion-safe:animate-spin" />
                <span className="min-w-0">{text.testing}</span>
              </>
            )}
            {test.status === "ok" && (
              <>
                <CircleCheck aria-hidden />
                <span className="min-w-0">{test.message ?? text.testOk}</span>
              </>
            )}
            {test.status === "error" && (
              <>
                <CircleAlert aria-hidden />
                <span className="min-w-0">{test.message ?? text.testError}</span>
              </>
            )}
          </p>
        </div>
      )}
      <div aria-live="polite" className="min-w-0 empty:hidden">
        {errors?.form && (
          <p
            data-slot="ai-provider-form-error"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-danger-soft p-2.5 text-sm text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0">{errors.form}</span>
          </p>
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

export { AiProviderForm }
