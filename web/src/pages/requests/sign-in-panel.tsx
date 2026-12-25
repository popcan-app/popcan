import { Button, Empty, LoadError } from "@popcan/ui"
import { KeyRound } from "lucide-react"
import { useState } from "react"
import { signinAnswer, signinGet, type SavedSignIn, type SignInView } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { SignInForm, SignInHead, SignInOutcome } from "../../cards/sign-in-form"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"

type Given = { values: Record<string, string>; save: true } | { saved: string } | { deny: true }

function SavedChoices({
  saved,
  busy,
  onPick,
}: {
  saved: readonly SavedSignIn[]
  busy: boolean
  onPick: (id: string) => void
}) {
  if (saved.length === 0) return null
  return (
    <div className="grid min-w-0 gap-1.5">
      <p className="text-xs text-muted-foreground">{t("signin.saved.title")}</p>
      <div className="flex min-w-0 flex-wrap gap-2">
        {saved.map((s) => (
          <Button key={s.id} className="max-w-full" disabled={busy} onClick={() => onPick(s.id)}>
            <KeyRound aria-hidden />
            <span dir="auto" className="truncate">
              {s.username && s.username !== s.name ? `${s.name} · ${s.username}` : s.name}
            </span>
          </Button>
        ))}
      </div>
    </div>
  )
}

const askedOf = (v: SignInView) => ({ ...v, package: v.package ?? "", site: v.site ?? "" })

const statusAt = (v: SignInView, now: number) =>
  v.status === "pending" && v.expiresAt * 1000 <= now ? "expired" : v.status

export function SignInBody({
  view,
  now,
  secure,
  busy,
  error,
  onGive,
}: {
  view: SignInView
  now: number
  secure: boolean
  busy: boolean
  error?: string
  onGive: (g: Given) => void
}) {
  const status = statusAt(view, now)
  return (
    <div className="grid min-w-0 gap-3">
      <SignInHead asked={askedOf(view)} />
      {status === "pending" ? (
        <>
          <SavedChoices saved={view.saved} busy={busy} onPick={(saved) => onGive({ saved })} />
          {!secure && <p className="text-sm text-warn">{t("signin.http")}</p>}
          <SignInForm
            fields={view.fields}
            busy={busy}
            error={error}
            note={t("signin.note")}
            onSubmit={(values) => onGive({ values, save: true })}
            onDeny={() => onGive({ deny: true })}
          />
        </>
      ) : (
        <SignInOutcome status={status} />
      )}
    </div>
  )
}

/** A sign-in an agent asks for, answered over the owner's own session. */
export function SignInPanel({ id, onDone }: { id: string; onDone?: () => void }) {
  const now = useNow(1000)
  const q = useQuery(`signin:${id}`, () => signinGet({ id }), 5000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  if (!q.data) {
    if (q.error instanceof ApiError && q.error.status === 404)
      return <Empty icon={<KeyRound />} title={t("signin.gone.title")} description={t("signin.gone.description")} />
    if (q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
    return null
  }
  const give = (g: Given) => {
    setBusy(true)
    setError(undefined)
    signinAnswer({ id }, { nonce: q.data?.nonce ?? "", ...g })
      .then(() => {
        q.reload()
        onDone?.()
      })
      .catch((e: unknown) => {
        setError(e instanceof Error && e.message ? e.message : t("app.error"))
        if (e instanceof ApiError && e.status === 409) q.reload()
      })
      .finally(() => setBusy(false))
  }
  return <SignInBody view={q.data} now={now} secure={window.isSecureContext} busy={busy} error={error} onGive={give} />
}

/** The same request in the chat's history: what was asked and how it ended. */
export function SignInState({ id }: { id: string }) {
  const now = useNow(1000)
  const { data } = useQuery(`signin:${id}`, () => signinGet({ id }), 5000)
  if (!data) return <p className="text-sm text-muted-foreground">{t("signin.title")}</p>
  const status = statusAt(data, now)
  return (
    <div className="grid min-w-0 gap-3">
      <SignInHead asked={askedOf(data)} />
      {status === "pending" ? (
        <p className="text-sm text-muted-foreground">{t("signin.below")}</p>
      ) : (
        <SignInOutcome status={status} />
      )}
    </div>
  )
}
