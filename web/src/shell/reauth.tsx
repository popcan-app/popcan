import { ConfirmItsYou, Dialog, DialogContent } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { sessionState, signIn } from "../api/api.gen"
import { minutesToWait } from "../api/problem"
import { ApiError } from "../api/request"
import { signInWithPasskey } from "../auth/passkey"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { dismissed, passkeysAvailable } from "../lib/webauthn"

export function needsReauth(e: unknown): boolean {
  return e instanceof ApiError && e.status === 428
}

function failed(e: unknown, way: "passkey" | "password", canPasskey: boolean): string {
  if (e instanceof ApiError && e.status === 429)
    return t(canPasskey ? "auth.confirm.pausedPasskey" : "auth.confirm.paused", { minutes: minutesToWait(e) })
  if (e instanceof ApiError && e.status === 401)
    return t(way === "passkey" ? "auth.error.passkeyRefused" : "auth.error.wrongPassword")
  return t("auth.error.generic")
}

function Ask({ onCancel, onDone }: { onCancel: () => void; onDone: () => void }) {
  const [none, setNone] = useState(false)
  const canPasskey = passkeysAvailable() && !none
  const [chosen, setMethod] = useState<"passkey" | "password">(canPasskey ? "passkey" : "password")
  const method = canPasskey ? chosen : "password"
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const root = useRef<HTMLDivElement>(null)
  const closed = useRef(new AbortController())
  useEffect(() => {
    const now = new AbortController()
    closed.current = now
    return () => now.abort()
  }, [])
  useEffect(() => {
    sessionState().then(
      (s) => setNone(s.passkeys === 0),
      () => undefined,
    )
  }, [])
  useEffect(() => {
    root.current
      ?.querySelector<HTMLElement>(method === "password" ? "input" : "[data-slot=confirm-its-you-passkey]")
      ?.focus({ preventScroll: true })
  }, [method])
  const run = (way: "passkey" | "password", ask: () => Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    const { signal } = closed.current
    ask()
      .then(() => signal.aborted || onDone())
      .catch((e: unknown) => {
        if (signal.aborted) return
        setError(dismissed(e) ? t("auth.error.passkeyStopped") : failed(e, way, canPasskey))
      })
      .finally(() => setBusy(false))
  }
  return (
    <div ref={root}>
      <ConfirmItsYou
        {...kitProps.confirmItsYou}
        usePasswordLabel={t("ui.confirmItsYou.usePasswordLabel")}
        usePasskeyLabel={t("ui.confirmItsYou.usePasskeyLabel")}
        className="pt-3 **:data-[slot=button]:max-md:min-h-11"
        method={method}
        onMethodChange={(next) => {
          setMethod(next)
          setError(undefined)
        }}
        pending={busy}
        error={error}
        passkeyLabel={busy ? t("auth.confirm.waiting") : kitProps.confirmItsYou.passkeyLabel}
        onPasskey={canPasskey ? () => run("passkey", () => signInWithPasskey(closed.current.signal)) : undefined}
        onPasswordSubmit={(password) => run("password", () => signIn({ password }))}
        onCancel={onCancel}
      />
    </div>
  )
}

/** Asks who is there again before something that needs a recent sign-in. */
export function Reauth({
  open,
  onOpenChange,
  onDone,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onDone: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        size="sm"
        title={t("auth.confirm.title")}
        description={t("auth.confirm.text")}
      >
        <Ask
          onCancel={() => onOpenChange(false)}
          onDone={() => {
            onOpenChange(false)
            onDone()
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
