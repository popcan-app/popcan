import { CircleAlert, Fingerprint, KeyRound } from "lucide-react"
import { useId, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"

export type SignInMethod = "passkey" | "password"

export interface PasswordCredentials {
  username: string
  password: string
}

export interface SignInFormProps extends Omit<ComponentProps<"div">, "onSubmit"> {
  onPasskey: () => void
  onPasswordSubmit?: (credentials: PasswordCredentials) => void
  method?: SignInMethod
  defaultMethod?: SignInMethod
  onMethodChange?: (method: SignInMethod) => void
  pending?: SignInMethod | null
  error?: ReactNode
  passkeyUnavailable?: ReactNode
  showUsername?: boolean
  defaultUsername?: string
  passkeyLabel?: string
  passwordLabel?: string
  usernameLabel?: string
  submitLabel?: string
  usePasswordLabel?: string
  usePasskeyLabel?: string
}

function readCredentials(event: FormEvent<HTMLFormElement>): PasswordCredentials {
  const data = new FormData(event.currentTarget)
  const username = data.get("username")
  const password = data.get("password")
  return {
    username: typeof username === "string" ? username : "",
    password: typeof password === "string" ? password : "",
  }
}

export interface SignInFormLabels {
  passkeyLabel: string
  passwordLabel: string
  usernameLabel: string
  submitLabel: string
  usePasswordLabel: string
  usePasskeyLabel: string
}

export const signInFormLabels: SignInFormLabels = {
  passkeyLabel: "Sign in with a passkey",
  passwordLabel: "Password",
  usernameLabel: "Username",
  submitLabel: "Sign in",
  usePasswordLabel: "Use a password instead",
  usePasskeyLabel: "Use a passkey instead",
}

const { usePasswordLabel: passwordSwitchDefault, usePasskeyLabel: passkeySwitchDefault } = signInFormLabels

function SignInForm({
  onPasskey,
  onPasswordSubmit,
  method,
  defaultMethod = "passkey",
  onMethodChange,
  pending = null,
  error,
  passkeyUnavailable,
  showUsername = false,
  defaultUsername,
  passkeyLabel = signInFormLabels.passkeyLabel,
  passwordLabel = signInFormLabels.passwordLabel,
  usernameLabel = signInFormLabels.usernameLabel,
  submitLabel = signInFormLabels.submitLabel,
  usePasswordLabel: passwordSwitchLabel = passwordSwitchDefault,
  usePasskeyLabel: passkeySwitchLabel = passkeySwitchDefault,
  className,
  ...props
}: SignInFormProps) {
  const [current, setCurrent] = useControllable(method, defaultMethod, onMethodChange)
  const reasonId = useId()
  const errorId = useId()
  const busy = pending !== null
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const canPassword = onPasswordSubmit !== undefined
  const showPassword = canPassword && current === "password"

  return (
    <div
      data-slot="sign-in-form"
      data-method={current}
      aria-busy={busy || undefined}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      {showPassword ? (
        <form
          data-slot="sign-in-password"
          className="grid min-w-0 gap-3"
          onSubmit={(event) => {
            event.preventDefault()
            if (busy) return
            onPasswordSubmit(readCredentials(event))
          }}
        >
          {showUsername && (
            <Field label={usernameLabel}>
              <Input name="username" autoComplete="username" defaultValue={defaultUsername} spellCheck={false} />
            </Field>
          )}
          <Field label={passwordLabel}>
            <Input
              name="password"
              type="password"
              autoComplete="current-password"
              required
              aria-invalid={hasError || undefined}
              aria-describedby={hasError ? errorId : undefined}
            />
          </Field>
          <Button type="submit" variant="primary" size="lg" loading={pending === "password"} disabled={busy}>
            {submitLabel}
          </Button>
        </form>
      ) : (
        <div className="grid min-w-0 gap-1.5">
          <Button
            data-slot="sign-in-passkey"
            variant="primary"
            size="lg"
            loading={pending === "passkey"}
            disabled={busy || Boolean(passkeyUnavailable)}
            aria-describedby={passkeyUnavailable ? reasonId : undefined}
            onClick={onPasskey}
          >
            <Fingerprint aria-hidden />
            <span className="truncate">{passkeyLabel}</span>
          </Button>
          {passkeyUnavailable && (
            <p id={reasonId} className="min-w-0 text-center text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {passkeyUnavailable}
            </p>
          )}
        </div>
      )}
      <div data-slot="sign-in-error" id={errorId} aria-live="assertive" className="-mt-3 min-w-0 not-empty:mt-0">
        {hasError && (
          <p className="flex min-w-0 items-start gap-1.5 rounded-lg bg-danger-soft px-3 py-2 text-sm text-danger [overflow-wrap:anywhere] [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0">
            <CircleAlert aria-hidden />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
      {canPassword && (
        <Button
          data-slot="sign-in-switch"
          variant="quiet"
          size="sm"
          className="justify-self-center"
          disabled={busy}
          onClick={() => setCurrent(showPassword ? "passkey" : "password")}
        >
          {showPassword ? <Fingerprint aria-hidden /> : <KeyRound aria-hidden />}
          <span className="truncate">{showPassword ? passkeySwitchLabel : passwordSwitchLabel}</span>
        </Button>
      )}
    </div>
  )
}

export { SignInForm }
