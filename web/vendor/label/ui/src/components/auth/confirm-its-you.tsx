import { CircleAlert, Fingerprint, ShieldCheck } from "lucide-react"
import { useId, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import type { SignInMethod } from "./sign-in-form"

export interface ConfirmItsYouProps extends Omit<ComponentProps<"div">, "onSubmit"> {
  action?: ReactNode
  onPasskey?: () => void
  onPasswordSubmit?: (password: string) => void
  onCancel?: () => void
  method?: SignInMethod
  defaultMethod?: SignInMethod
  onMethodChange?: (method: SignInMethod) => void
  pending?: boolean
  error?: ReactNode
  passkeyLabel?: string
  passwordLabel?: string
  confirmLabel?: string
  cancelLabel?: string
  usePasswordLabel?: string
  usePasskeyLabel?: string
}

function readPassword(event: FormEvent<HTMLFormElement>): string {
  const value = new FormData(event.currentTarget).get("password")
  return typeof value === "string" ? value : ""
}

export interface ConfirmItsYouLabels {
  passkeyLabel: string
  passwordLabel: string
  confirmLabel: string
  cancelLabel: string
  usePasswordLabel: string
  usePasskeyLabel: string
}

export const confirmItsYouLabels: ConfirmItsYouLabels = {
  passkeyLabel: "Use a passkey",
  passwordLabel: "Password",
  confirmLabel: "Confirm",
  cancelLabel: "Cancel",
  usePasswordLabel: "Use a password instead",
  usePasskeyLabel: "Use a passkey instead",
}

const { usePasswordLabel: passwordSwitchDefault, usePasskeyLabel: passkeySwitchDefault } = confirmItsYouLabels

function ConfirmItsYou({
  action,
  onPasskey,
  onPasswordSubmit,
  onCancel,
  method,
  defaultMethod,
  onMethodChange,
  pending = false,
  error,
  passkeyLabel = confirmItsYouLabels.passkeyLabel,
  passwordLabel = confirmItsYouLabels.passwordLabel,
  confirmLabel = confirmItsYouLabels.confirmLabel,
  cancelLabel = confirmItsYouLabels.cancelLabel,
  usePasswordLabel: passwordSwitchLabel = passwordSwitchDefault,
  usePasskeyLabel: passkeySwitchLabel = passkeySwitchDefault,
  className,
  ...props
}: ConfirmItsYouProps) {
  const fallback: SignInMethod = defaultMethod ?? (onPasskey ? "passkey" : "password")
  const [current, setCurrent] = useControllable(method, fallback, onMethodChange)
  const both = onPasskey !== undefined && onPasswordSubmit !== undefined
  const usePassword = onPasswordSubmit !== undefined && (current === "password" || onPasskey === undefined)
  const errorId = useId()
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  const cancel = onCancel && (
    <Button disabled={pending} onClick={onCancel}>
      {cancelLabel}
    </Button>
  )

  return (
    <div
      data-slot="confirm-its-you"
      data-method={usePassword ? "password" : "passkey"}
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-3", className)}
      {...props}
    >
      {action && (
        <div className="flex min-w-0 items-start gap-2.5 rounded-lg bg-surface-2 px-3 py-2 text-sm [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground">
          <ShieldCheck aria-hidden />
          <div className="min-w-0 [overflow-wrap:anywhere]">{action}</div>
        </div>
      )}
      {usePassword ? (
        <form
          data-slot="confirm-its-you-password"
          className="grid min-w-0 gap-3"
          onSubmit={(event) => {
            event.preventDefault()
            if (!pending) onPasswordSubmit(readPassword(event))
          }}
        >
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
          <div className="flex min-w-0 flex-wrap justify-end gap-2">
            {cancel}
            <Button type="submit" variant="primary" loading={pending} disabled={pending}>
              {confirmLabel}
            </Button>
          </div>
        </form>
      ) : (
        <div className="flex min-w-0 flex-wrap justify-end gap-2">
          {cancel}
          <Button
            data-slot="confirm-its-you-passkey"
            variant="primary"
            loading={pending}
            disabled={pending}
            onClick={onPasskey}
          >
            <Fingerprint aria-hidden />
            <span className="truncate">{passkeyLabel}</span>
          </Button>
        </div>
      )}
      <div
        data-slot="confirm-its-you-error"
        id={errorId}
        aria-live="assertive"
        className="-mt-3 min-w-0 not-empty:mt-0"
      >
        {hasError && (
          <p className="flex min-w-0 items-start gap-1.5 text-sm text-danger [overflow-wrap:anywhere] [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0">
            <CircleAlert aria-hidden />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
      {both && (
        <Button
          data-slot="confirm-its-you-switch"
          variant="quiet"
          size="sm"
          className="justify-self-start"
          disabled={pending}
          onClick={() => setCurrent(usePassword ? "passkey" : "password")}
        >
          <span className="truncate">{usePassword ? passkeySwitchLabel : passwordSwitchLabel}</span>
        </Button>
      )}
    </div>
  )
}

export { ConfirmItsYou }
