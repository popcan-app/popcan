import { Button, Callout } from "@popcan/ui"
import { Check, Clock } from "lucide-react"
import { useEffect, useState } from "react"
import { sessionExtend } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { clock } from "../lib/format"
import { hasOpenText } from "../lib/kept-text"
import { pollWhileShown } from "../lib/page-visible"
import { useNow } from "../lib/use-now"

export const SESSION_WARN_S = 15 * 60

const LONGER_MS = 6_000

export type SessionEnd = "far" | "near" | "over"

export function sessionEnd(expires: number | undefined, nowMs: number): SessionEnd {
  if (!expires) return "far"
  const left = expires - nowMs / 1000
  if (left <= 0) return "over"
  return left <= SESSION_WARN_S ? "near" : "far"
}

/** Says, in the sign-in's last minutes, when it ends, and gives it another hour while the server allows (WCAG 2.2.1). */
export function SessionEndWarning({
  expires,
  onChanged,
  onSignIn,
}: {
  expires: number | undefined
  onChanged: () => void
  /** Ends this sign-in here and now, with the open text kept */
  onSignIn: () => void
}) {
  const now = useNow(15_000)
  const [busy, setBusy] = useState(false)
  const [final, setFinal] = useState(false)
  const [failed, setFailed] = useState(false)
  const [asked, setAsked] = useState<number>()
  const end = sessionEnd(expires, now)
  useEffect(() => {
    if (end === "far") return undefined
    if (end === "over") {
      onChanged()
      return undefined
    }
    return pollWhileShown(onChanged, 60_000)
  }, [end, onChanged])
  useEffect(() => {
    if (asked === undefined || end !== "far") return undefined
    const id = setTimeout(() => setAsked(undefined), LONGER_MS)
    return () => clearTimeout(id)
  }, [asked, end])
  const longer = asked !== undefined && end === "far" && expires !== undefined && expires > asked
  if (longer)
    return (
      <div role="status" className="pointer-events-auto">
        <Callout
          tone="success"
          icon={<Check aria-hidden />}
          title={t("auth.session.longer", { time: clock(expires) })}
        />
      </div>
    )
  if (end !== "near" || !expires) return null
  const extend = () => {
    setBusy(true)
    setFailed(false)
    sessionExtend()
      .then(() => {
        setAsked(expires)
        onChanged()
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 409) setFinal(true)
        else setFailed(true)
      })
      .finally(() => setBusy(false))
  }
  return (
    <div className="pointer-events-auto">
      <Callout
        role="alert"
        tone="warn"
        icon={<Clock aria-hidden />}
        title={t("auth.session.ending", { time: clock(expires) })}
        actions={
          final ? (
            <Button size="sm" className="max-md:min-h-11" onClick={onSignIn}>
              {t("auth.session.again")}
            </Button>
          ) : (
            <Button size="sm" className="max-md:min-h-11" loading={busy} disabled={busy} onClick={extend}>
              {t("auth.session.stay")}
            </Button>
          )
        }
      >
        {final
          ? t(hasOpenText() ? "auth.session.finalKept" : "auth.session.final")
          : failed
            ? t("auth.session.failed")
            : t("auth.session.hint")}
      </Callout>
    </div>
  )
}
