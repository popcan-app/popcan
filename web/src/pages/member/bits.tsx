import { Fingerprint, LoaderCircle } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import type { Art } from "../../auth/art"
import { Actions, Big, Entry, Problem, Side } from "../../auth/frame"
import { cancelledIsUndone, LEFT, MEMBER, passkeyUnlessCancelled } from "../../auth/passkey"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { dismissed, passkeysAvailable } from "../../lib/webauthn"

export const Waiting = ({ children }: { children: ReactNode }) => (
  <p role="status" className="flex min-h-12 items-center justify-center gap-2.5 text-base">
    <LoaderCircle aria-hidden className="size-4.5 motion-safe:animate-spin" />
    {children}
  </p>
)

export interface Say {
  say: string
  calm?: boolean
}

/** Why a passkey did not let somebody in, in words for them. */
export function refused(e: unknown): Say {
  if (dismissed(e)) return { say: t("member.error.stopped"), calm: true }
  return { say: t(codeOf(e) === "passkey-refused" ? "member.error.refused" : "member.error.generic") }
}

/** The sign-in of an invited person. */
export function MemberSignIn({
  step,
  title,
  text,
  art = "can",
  off,
  onDone,
}: {
  step: string
  title: string
  text: string
  art?: Art
  off?: boolean
  onDone: () => void
}) {
  const [at, setAt] = useState<"ask" | "waiting" | "lost">("ask")
  const [broken, setBroken] = useState<Say>()
  const waiting = useRef<AbortController>(undefined)
  useEffect(() => () => waiting.current?.abort(LEFT), [])
  const can = passkeysAvailable()
  const go = () => {
    const cancel = new AbortController()
    waiting.current = cancel
    setBroken(undefined)
    setAt("waiting")
    cancelledIsUndone()
      .then(() => passkeyUnlessCancelled(cancel.signal, MEMBER))
      .then(onDone, (e: unknown) => {
        if (waiting.current !== cancel) return
        setAt("ask")
        setBroken(refused(e))
      })
  }
  const stop = () => {
    waiting.current?.abort()
    waiting.current = undefined
    setAt("ask")
    setBroken({ say: t("member.error.stopped"), calm: true })
  }
  if (at === "waiting")
    return (
      <Entry step={`${step}:waiting`} art="touch" title={t("auth.waiting.title")} text={t("auth.waiting.text")}>
        <Actions>
          <Waiting>{t("auth.waiting.status")}</Waiting>
          <Side onClick={stop}>{t("common.action.cancel")}</Side>
        </Actions>
      </Entry>
    )
  if (at === "lost")
    return (
      <Entry step={`${step}:lost`} art="key" title={t("member.sign.lostTitle")} text={t("member.sign.lost")}>
        <Actions>
          <Side onClick={() => setAt("ask")}>{t("auth.action.backToSignIn")}</Side>
        </Actions>
      </Entry>
    )
  return (
    <Entry step={step} art={art} off={off} title={title} text={text}>
      <Problem calm={broken?.calm}>{can ? broken?.say : t("member.account.keysHere")}</Problem>
      <Actions>
        <Big disabled={!can} onClick={go}>
          <Fingerprint aria-hidden />
          {t("auth.signIn.passkey")}
        </Big>
        <Side onClick={() => setAt("lost")}>{t("member.sign.noKey")}</Side>
      </Actions>
    </Entry>
  )
}

export function NoAnswer({ onRetry }: { onRetry: () => void }) {
  return (
    <Entry step="unreachable" art="apart" off title={t("member.unreachable.title")} text={t("member.unreachable.text")}>
      <Big variant="neutral" onClick={onRetry}>
        {t("common.action.retry")}
      </Big>
    </Entry>
  )
}

export const NotHere = () => (
  <Entry step="off" art="apart" off title={t("member.off.title")} text={t("member.off.text")} />
)
