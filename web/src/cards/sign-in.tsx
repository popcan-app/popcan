import { Button } from "@popcan/ui"
import { useMemo, useState } from "react"
import { t } from "../i18n"
import { useNow } from "../lib/use-now"
import type { CardProps } from "./card-props"
import { canSeal } from "./hpke"
import { SignInForm, SignInHead, SignInOutcome } from "./sign-in-form"
import { answerCode, isOpen, readSignIn, sealAnswer, type SignInCardData, type SignInStatus } from "./sign-in-model"
import { Unreadable } from "./unreadable"

const MAX_REASON = 300
const ANSWER = "credentials_answer"

function OpenPage({ link, open }: { link: string; open?: (url: string) => void }) {
  if (!link) return null
  return (
    <div className="grid min-w-0 gap-1.5">
      <p className="text-sm">{t("cards.signin.linkOnly")}</p>
      {open && (
        <div>
          <Button variant="primary" onClick={() => open(link)}>
            {t("cards.signin.open")}
          </Button>
        </div>
      )}
      <a
        href={link}
        target="_blank"
        rel="noopener noreferrer"
        className="min-w-0 font-mono text-xs underline [overflow-wrap:anywhere]"
      >
        {link}
      </a>
    </div>
  )
}

interface AskProps extends Pick<CardProps, "call" | "note" | "open"> {
  data: SignInCardData
  code: string
  sealing: boolean
}

function Ask({ data, code, sealing, call, note, open }: AskProps) {
  const now = useNow(1000)
  const [answered, setAnswered] = useState<SignInStatus>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const late = data.expiresAt > 0 && data.expiresAt * 1000 <= now
  const status = answered ?? (isOpen(data.status) && late ? "expired" : data.status)

  const send = (args: () => Promise<Record<string, unknown>>, done: SignInStatus, told: string) => {
    if (!call || busy) return
    setBusy(true)
    setError(undefined)
    args()
      .then((a) => call(ANSWER, { id: data.id, code, ...a }))
      .then(() => {
        setAnswered(done)
        note?.(told)
      })
      .catch((err: unknown) => {
        const reason = err instanceof Error ? err.message : String(err)
        setError(t("cards.signin.failed", { reason: reason.slice(0, MAX_REASON) }))
      })
      .finally(() => setBusy(false))
  }

  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.signin.title", { name: data.label || data.site })}>
      <SignInHead asked={data} />
      {!isOpen(status) ? (
        <SignInOutcome status={status} />
      ) : sealing && call && code && data.publicKey ? (
        <SignInForm
          fields={data.fields}
          busy={busy}
          error={error}
          note={t("cards.signin.note")}
          onSubmit={(values, save) =>
            send(
              async () => ({ ...(await sealAnswer(data, values)), ...(save ? { save } : {}) }),
              "answered",
              "The owner answered the sign-in card. Call credentials_wait for the reference.",
            )
          }
          onDeny={() => send(() => Promise.resolve({ deny: true }), "denied", "The owner refused to sign in.")}
        />
      ) : (
        <OpenPage link={data.link} open={open} />
      )}
    </section>
  )
}

/** The sign-in card in a client. It asks for values only when it can encrypt them; otherwise it shows the way to the panel. */
export function SignInCard({ data, meta, call, note, open, sealing = canSeal() }: CardProps & { sealing?: boolean }) {
  const read = useMemo(() => readSignIn(data), [data])
  if (!read) return <Unreadable />
  return <Ask data={read} code={answerCode(meta)} sealing={sealing} call={call} note={note} open={open} />
}
