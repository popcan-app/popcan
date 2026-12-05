import { Eye, EyeOff } from "lucide-react"
import { useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { OtpCode } from "../vault/otp-code"

export interface LoginValues {
  name: string
  username: string
  password: string
  url: string
  totpSecret: string
}

export type LoginField = keyof LoginValues

export interface LoginFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children" | "onCopy"> {
  values?: LoginValues
  defaultValues?: LoginValues
  onValuesChange?: (values: LoginValues) => void
  onSubmit?: (values: LoginValues) => void
  onCancel?: () => void
  errors?: Partial<Record<LoginField, ReactNode>>
  code?: string
  now?: number
  issuedAt?: number
  period?: number
  onCopyCode?: (code: string) => void
  codeCopied?: boolean
  revealed?: boolean
  defaultRevealed?: boolean
  onRevealedChange?: (revealed: boolean) => void
  pending?: boolean
  disabled?: boolean
  labels?: Partial<LoginFormLabels>
}

export type LoginFormLabels = Record<
  LoginField | "preview" | "previewHint" | "save" | "cancel" | "show" | "hide",
  string
>

const emptyValues: LoginValues = { name: "", username: "", password: "", url: "", totpSecret: "" }
const noErrors: Partial<Record<LoginField, ReactNode>> = {}

export const loginFormLabels: LoginFormLabels = {
  name: "Name",
  username: "Username",
  password: "Password",
  url: "Website",
  totpSecret: "One-time code secret",
  preview: "Current code",
  previewHint: "Paste the secret or the otpauth link to see the code",
  save: "Save",
  cancel: "Cancel",
  show: "Show password",
  hide: "Hide password",
}

function LoginForm({
  values,
  defaultValues = emptyValues,
  onValuesChange,
  onSubmit,
  onCancel,
  errors = noErrors,
  code,
  now = 0,
  issuedAt = 0,
  period = 30,
  onCopyCode,
  codeCopied = false,
  revealed,
  defaultRevealed = false,
  onRevealedChange,
  pending = false,
  disabled = false,
  labels,
  className,
  ...props
}: LoginFormProps) {
  const [current, setCurrent] = useControllable(values, defaultValues, onValuesChange)
  const [shown, setShown] = useControllable(revealed, defaultRevealed, onRevealedChange)
  const text = { ...loginFormLabels, ...labels }
  const locked = disabled || pending
  const set = (field: LoginField, value: string) => setCurrent({ ...current, [field]: value })
  const toggle = useMemo(
    () => (
      <IconButton
        size="sm"
        label={shown ? text.hide : text.show}
        aria-pressed={shown}
        disabled={locked}
        onClick={() => setShown(!shown)}
      >
        {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
      </IconButton>
    ),
    [shown, text.hide, text.show, locked, setShown],
  )

  return (
    <form
      data-slot="login-form"
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-3", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (!locked) onSubmit?.(current)
      }}
      {...props}
    >
      <Field label={text.name} error={errors.name} disabled={locked}>
        <Input value={current.name} autoComplete="off" onChange={(event) => set("name", event.currentTarget.value)} />
      </Field>
      <Field label={text.url} error={errors.url} disabled={locked}>
        <Input
          value={current.url}
          type="url"
          inputMode="url"
          spellCheck={false}
          autoComplete="off"
          placeholder="https://"
          onChange={(event) => set("url", event.currentTarget.value)}
        />
      </Field>
      <Field label={text.username} error={errors.username} disabled={locked}>
        <Input
          value={current.username}
          spellCheck={false}
          autoComplete="off"
          onChange={(event) => set("username", event.currentTarget.value)}
        />
      </Field>
      <Field label={text.password} error={errors.password} disabled={locked}>
        <Input
          value={current.password}
          type={shown ? "text" : "password"}
          spellCheck={false}
          autoComplete="new-password"
          className="font-mono"
          onChange={(event) => set("password", event.currentTarget.value)}
          end={toggle}
        />
      </Field>
      <Field label={text.totpSecret} error={errors.totpSecret} disabled={locked}>
        <Input
          value={current.totpSecret}
          spellCheck={false}
          autoComplete="off"
          className="font-mono"
          onChange={(event) => set("totpSecret", event.currentTarget.value)}
        />
      </Field>
      <div data-slot="login-form-preview" className="grid min-w-0 gap-1 rounded-lg bg-surface-2 px-3 py-2">
        <span className="text-xs font-medium text-muted-foreground">{text.preview}</span>
        <div className="min-w-0">
          {code ? (
            <OtpCode
              code={code}
              now={now}
              issuedAt={issuedAt}
              period={period}
              label={text.preview}
              onCopy={onCopyCode}
              copied={codeCopied}
            />
          ) : (
            <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{text.previewHint}</p>
          )}
        </div>
      </div>
      {(onSubmit || onCancel) && (
        <div className="flex min-w-0 flex-wrap justify-end gap-2">
          {onCancel && (
            <Button disabled={pending} onClick={onCancel}>
              {text.cancel}
            </Button>
          )}
          {onSubmit && (
            <Button type="submit" variant="primary" loading={pending} disabled={locked}>
              {text.save}
            </Button>
          )}
        </div>
      )}
    </form>
  )
}

export { LoginForm }
