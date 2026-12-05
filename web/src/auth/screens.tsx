import { AuthLayout, Button, Field, Input, SidebarBrand, SignInForm } from "@popcan/ui"
import { Cylinder } from "lucide-react"
import { useState, type FormEvent } from "react"
import { passkeySignInBegin, passkeySignInFinish, recover, setup, signIn } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { getPasskey, passkeysAvailable } from "../lib/webauthn"
import { kitProps } from "../i18n/kit.gen"

const brand = <SidebarBrand logo={<Cylinder />} name="popcan" />

function errorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 401) return t("auth.error.wrongPassword")
    if (e.status === 429) return t("auth.error.rateLimited")
    if (e.status === 400) return t("auth.error.badLink")
  }
  return t("auth.error.generic")
}

export function SignIn({ hasOwner, passkeys, onDone }: { hasOwner: boolean; passkeys: number; onDone: () => void }) {
  const [pending, setPending] = useState<"passkey" | "password" | null>(null)
  const [error, setError] = useState<string>()
  if (!hasOwner) {
    return (
      <AuthLayout
        {...kitProps.authLayout}
        brand={brand}
        title={t("auth.signIn.title")}
        description={t("auth.signIn.noOwner")}
      >
        {null}
      </AuthLayout>
    )
  }
  const canPasskey = passkeys > 0 && passkeysAvailable()
  return (
    <AuthLayout
      {...kitProps.authLayout}
      brand={brand}
      title={t("auth.signIn.title")}
      description={t("auth.signIn.description")}
    >
      <SignInForm
        {...kitProps.signInForm}
        defaultMethod={canPasskey ? "passkey" : "password"}
        pending={pending}
        error={error}
        passkeyUnavailable={canPasskey ? undefined : t("auth.passkey.unavailable")}
        passwordLabel={t("auth.field.password")}
        onPasskey={async () => {
          setPending("passkey")
          setError(undefined)
          try {
            const b = await passkeySignInBegin()
            const response = await getPasskey(b.options)
            await passkeySignInFinish({ ceremony: b.ceremony, response })
            onDone()
          } catch (e) {
            setError(errorText(e))
          } finally {
            setPending(null)
          }
        }}
        onPasswordSubmit={async ({ password }) => {
          setPending("password")
          setError(undefined)
          try {
            await signIn({ password })
            onDone()
          } catch (e) {
            setError(errorText(e))
          } finally {
            setPending(null)
          }
        }}
      />
    </AuthLayout>
  )
}

function readForm(e: FormEvent<HTMLFormElement>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of new FormData(e.currentTarget)) if (typeof v === "string") out[k] = v
  return out
}

export function SetupOrRecover({ purpose, onDone }: { purpose: "setup" | "recover"; onDone: () => void }) {
  const token = typeof window === "undefined" ? "" : window.location.hash.slice(1)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string>()
  const onSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const f = readForm(e)
    const password = f.password ?? ""
    if (password.length < 10) return setError(t("auth.setup.short"))
    if (password !== f.confirm) return setError(t("auth.setup.mismatch"))
    setPending(true)
    setError(undefined)
    try {
      if (purpose === "setup") await setup({ token, name: f.name ?? "", password })
      else await recover({ token, password })
      window.history.replaceState(null, "", "/")
      onDone()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setPending(false)
    }
  }
  return (
    <AuthLayout
      {...kitProps.authLayout}
      brand={brand}
      title={t(purpose === "setup" ? "auth.setup.title" : "auth.recover.title")}
      description={t(purpose === "setup" ? "auth.setup.description" : "auth.recover.description")}
    >
      <form className="grid min-w-0 gap-3" onSubmit={onSubmit}>
        {purpose === "setup" ? (
          <Field label={t("auth.field.name")}>
            <Input name="name" autoComplete="name" maxLength={80} />
          </Field>
        ) : null}
        <Field label={t("auth.field.password")}>
          <Input name="password" type="password" autoComplete="new-password" required minLength={10} />
        </Field>
        <Field label={t("auth.field.confirm")}>
          <Input name="confirm" type="password" autoComplete="new-password" required minLength={10} />
        </Field>
        {error ? (
          <p role="alert" className="rounded-lg bg-danger-soft px-3 py-2 text-sm text-danger">
            {error}
          </p>
        ) : null}
        <Button type="submit" variant="primary" size="lg" loading={pending} disabled={pending || !token}>
          {t(purpose === "setup" ? "auth.setup.submit" : "auth.recover.submit")}
        </Button>
      </form>
    </AuthLayout>
  )
}
