import { Button, Dialog, DialogContent, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { passkeySignInBegin, passkeySignInFinish, signIn } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { formText } from "../lib/form"
import { getPasskey, passkeysAvailable } from "../lib/webauthn"
import { kitProps } from "../i18n/kit.gen"

export function needsReauth(e: unknown): boolean {
  return e instanceof ApiError && e.status === 428
}

export function Reauth({
  open,
  onOpenChange,
  onDone,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onDone: () => void
}) {
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const done = () => {
    setBusy(false)
    onOpenChange(false)
    onDone()
  }
  const fail = () => {
    setBusy(false)
    setError(t("app.reauth.failed"))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("app.reauth.title")}
        description={t("app.reauth.description")}
        footer={
          passkeysAvailable() ? (
            <Button
              disabled={busy}
              onClick={() => {
                setBusy(true)
                passkeySignInBegin()
                  .then(async (b) =>
                    passkeySignInFinish({ ceremony: b.ceremony, response: await getPasskey(b.options) }),
                  )
                  .then(done, fail)
              }}
            >
              {t("app.reauth.passkey")}
            </Button>
          ) : undefined
        }
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const password = formText(e.currentTarget, "password")
            setBusy(true)
            signIn({ password }).then(done, fail)
          }}
        >
          <Field label={t("auth.field.password")} error={error}>
            <Input name="password" type="password" autoComplete="current-password" required />
          </Field>
          <Button type="submit" variant="primary" disabled={busy}>
            {t("app.reauth.confirm")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
