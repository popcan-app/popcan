import { Field, Input, cn } from "@popcan/ui"
import { Fingerprint, LoaderCircle } from "lucide-react"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { recover, recoverCode, recoveryCodes, setupCheck, signIn } from "../api/api.gen"
import { codeOf, minutesToWait } from "../api/problem"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { clock } from "../lib/format"
import { navigate } from "../lib/router"
import { MY_APPS } from "../pages/member/paths"
import { dismissed, passkeysAvailable } from "../lib/webauthn"
import {
  Actions,
  Big,
  bigField,
  bigInput,
  ServerCommand,
  Entry,
  Form,
  openLink,
  Problem,
  RECOVER_COMMAND,
  Secret,
  Side,
  Steps,
} from "./frame"
import { useLinkToken } from "./link-token"
import { cancelledIsUndone, LEFT, passkeyUnlessCancelled } from "./passkey"

type Step = "passkey" | "waiting" | "password" | "pause" | "code" | "console" | "fresh" | "late" | "back"

export const MIN_PASSWORD = 10
const CODE_LENGTH = 12

interface Way {
  token: string
  /** Until when a recovery code lets a password be set, in Unix seconds; a link has none */
  expires?: number
}

const isDead = (e: unknown) => codeOf(e) === "link-used" || codeOf(e) === "link-expired"

const refusal = (e: unknown): string => {
  const code = codeOf(e)
  if (code === "passkey-refused") return t("auth.error.passkeyRefused")
  if (code === "passkey-expired") return t("auth.error.passkeyExpired")
  return t("auth.error.generic")
}

function FreshPassword({
  way,
  kept,
  onDone,
  onLate,
}: {
  way: Way
  kept: boolean
  onDone: () => void
  onLate: () => void
}) {
  const [text, setText] = useState("")
  const [again, setAgain] = useState("")
  const [error, setError] = useState<{ at: "text" | "again" | "all"; say: string }>()
  const [busy, setBusy] = useState(false)
  const submit = () => {
    if (busy) return
    if (text.length < MIN_PASSWORD) return setError({ at: "text", say: t("auth.error.short") })
    if (text !== again) return setError({ at: "again", say: t("auth.error.mismatch") })
    setBusy(true)
    setError(undefined)
    cancelledIsUndone()
      .then(() => recover({ token: way.token, password: text }))
      .then(onDone)
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 400) onLate()
        else setError({ at: "all", say: t("auth.error.generic") })
      })
      .finally(() => setBusy(false))
  }
  const at = (field: string) => (error?.at === field ? error.say : undefined)
  return (
    <Entry
      step="fresh"
      art="key"
      count={text.length}
      kept={kept}
      title={t("auth.fresh.title")}
      text={t(way.expires ? "auth.fresh.fromCode" : "auth.fresh.fromLink")}
    >
      <Form onSubmit={submit}>
        <Secret
          first
          label={t("auth.fresh.label")}
          hint={t("auth.fresh.hint")}
          autoComplete="new-password"
          value={text}
          onChange={(v) => {
            setText(v)
            setError(undefined)
          }}
          error={at("text")}
        />
        <Secret
          label={t("auth.fresh.again")}
          autoComplete="new-password"
          value={again}
          onChange={(v) => {
            setAgain(v)
            setError(undefined)
          }}
          error={at("again")}
        />
        <Problem>{at("all")}</Problem>
        <Big type="submit" loading={busy}>
          {t("auth.fresh.submit")}
        </Big>
        {way.expires ? (
          <p className="text-sm text-pretty text-muted-foreground">
            {t("auth.fresh.time", { time: clock(way.expires) })}
          </p>
        ) : null}
      </Form>
    </Entry>
  )
}

function InAgain({ kept, onDone }: { kept: boolean; onDone: (to?: string) => void }) {
  const [left, setLeft] = useState<number>()
  useEffect(() => {
    recoveryCodes().then(
      (codes) => setLeft(codes.left),
      () => undefined,
    )
  }, [])
  return (
    <Entry step="back" art={kept ? "kept" : "can"} title={t("auth.back.title")} text={t("auth.back.text")}>
      {left === undefined && !kept ? null : (
        <div className="grid gap-2 text-base text-pretty">
          {left === undefined ? null : <p>{t("auth.back.left", { count: left })}</p>}
          {kept ? <p>{t("auth.back.kept")}</p> : null}
        </div>
      )}
      <Actions>
        <Big onClick={() => onDone()}>{t("auth.action.home")}</Big>
        <Side onClick={() => onDone("/settings/account")}>{t("auth.back.account")}</Side>
      </Actions>
    </Entry>
  )
}

const consoleSteps = () => [
  t("auth.console.signIn"),
  <>
    <span>{t("auth.console.run")}</span>
    <ServerCommand>{RECOVER_COMMAND}</ServerCommand>
  </>,
  openLink(t("auth.console.open")),
]

export interface SignInProps {
  passkeys: number
  /** The panel was open in this tab when the sign-in ended */
  ended?: boolean
  /** Something typed in the panel waits in this tab */
  kept?: boolean
  start?: "code"
  /** People the owner invited come in here too */
  members?: boolean
  onDone: () => void
}

export function SignIn({
  passkeys,
  ended = false,
  kept = false,
  start,
  members = false,
  onDone,
}: SignInProps): ReactNode {
  const canPasskey = passkeys > 0 && passkeysAvailable()
  const insecure = passkeys > 0 && typeof window !== "undefined" && !window.isSecureContext
  const home: Step = canPasskey ? "passkey" : "password"
  const [step, setStep] = useState<Step>(start ?? home)
  const [text, setText] = useState("")
  const [error, setError] = useState<string>()
  const [broken, setBroken] = useState<{ say: string; calm?: boolean }>()
  const [busy, setBusy] = useState(false)
  const [minutes, setMinutes] = useState(1)
  const [way, setWay] = useState<Way>({ token: "" })
  const asked = useRef(0)
  const waiting = useRef<AbortController>(undefined)

  useEffect(() => () => waiting.current?.abort(LEFT), [])
  useEffect(() => {
    const look = () => {
      if (ended && !document.hidden) onDone()
    }
    document.addEventListener("visibilitychange", look)
    return () => document.removeEventListener("visibilitychange", look)
  }, [ended, onDone])

  const to = (next: Step, say?: { say: string; calm?: boolean }) => {
    asked.current++
    waiting.current?.abort()
    waiting.current = undefined
    setStep(next)
    setText("")
    setError(undefined)
    setBroken(say)
    setBusy(false)
  }
  const type = (v: string) => {
    setText(v)
    setError(undefined)
    setBroken(undefined)
  }
  const passkey = () => {
    to("waiting")
    const mine = asked.current
    const cancel = new AbortController()
    waiting.current = cancel
    const run = cancelledIsUndone().then(() => passkeyUnlessCancelled(cancel.signal))
    run.then(
      () => {
        waiting.current = undefined
        onDone()
      },
      (e: unknown) => {
        if (mine !== asked.current) {
          if (!dismissed(e)) onDone()
          return
        }
        to("passkey", dismissed(e) ? { say: t("auth.error.passkeyStopped"), calm: true } : { say: refusal(e) })
      },
    )
  }
  const password = () => {
    if (busy) return
    if (!text) return setError(t("auth.error.emptyPassword"))
    setBusy(true)
    cancelledIsUndone()
      .then(() => signIn({ password: text }))
      .then(onDone)
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 429) {
          setMinutes(minutesToWait(e))
          to("pause")
        } else if (e instanceof ApiError && e.status === 401) setError(t("auth.error.wrongPassword"))
        else setBroken({ say: t("auth.error.generic") })
      })
      .finally(() => setBusy(false))
  }
  const code = () => {
    if (busy) return
    if (!text.trim()) return setError(t("auth.error.emptyCode"))
    if (text.replace(/[\s-]/g, "").length !== CODE_LENGTH) return setError(t("auth.error.wrongCode"))
    setBusy(true)
    recoverCode({ code: text.trim() })
      .then((r) => {
        setWay(r)
        to("fresh")
      })
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 429)
          setError(t("auth.error.manyCodes", { minutes: minutesToWait(e) }))
        else if (e instanceof ApiError && e.status < 500) setError(t("auth.error.wrongCode"))
        else setBroken({ say: t("auth.error.generic") })
      })
      .finally(() => setBusy(false))
  }
  const back = (
    <Side variant="quiet" onClick={() => to(home)}>
      {t("auth.action.backToSignIn")}
    </Side>
  )

  const invited = members ? (
    <Side variant="quiet" onClick={() => navigate(MY_APPS)}>
      {t("auth.signIn.invited")}
    </Side>
  ) : null

  switch (step) {
    case "passkey":
      return (
        <Entry
          step={step}
          art={kept ? "kept" : "can"}
          kept={kept}
          title={t(ended ? "auth.ended.title" : "auth.signIn.title")}
          text={t(ended ? "auth.ended.text" : "auth.signIn.passkeyText")}
        >
          <Problem calm={broken?.calm}>{broken?.say}</Problem>
          <Actions>
            <Big onClick={passkey}>
              <Fingerprint aria-hidden />
              {t("auth.signIn.passkey")}
            </Big>
            <Side onClick={() => to("password")}>{t("auth.signIn.usePassword")}</Side>
            {invited}
          </Actions>
        </Entry>
      )
    case "waiting":
      return (
        <Entry step={step} art="touch" title={t("auth.waiting.title")} text={t("auth.waiting.text")}>
          <Actions>
            <p role="status" className="flex min-h-12 items-center justify-center gap-2.5 text-base">
              <LoaderCircle aria-hidden className="size-4.5 motion-safe:animate-spin" />
              {t("auth.waiting.status")}
            </p>
            <Side onClick={() => to("passkey", { say: t("auth.error.passkeyStopped"), calm: true })}>
              {t("common.action.cancel")}
            </Side>
          </Actions>
        </Entry>
      )
    case "password":
      return (
        <Entry
          step={step}
          art={kept ? "kept" : "dots"}
          count={text.length}
          kept={kept}
          title={t(ended ? "auth.ended.title" : "auth.signIn.title")}
          text={t(insecure ? "auth.signIn.insecure" : ended ? "auth.ended.text" : "auth.signIn.passwordText")}
        >
          <Form onSubmit={password}>
            <Secret
              first
              label={t("auth.field.password")}
              autoComplete="current-password"
              value={text}
              onChange={type}
              error={error}
            />
            <Problem>{broken?.say}</Problem>
            <Actions>
              <Big type="submit" loading={busy}>
                {t("auth.signIn.submit")}
              </Big>
              {canPasskey ? (
                <Side onClick={passkey}>
                  <Fingerprint aria-hidden />
                  {t("auth.signIn.usePasskey")}
                </Side>
              ) : null}
              <Side variant="quiet" onClick={() => to("code")}>
                {t("auth.signIn.forgot")}
              </Side>
              {invited}
            </Actions>
          </Form>
        </Entry>
      )
    case "pause":
      return (
        <Entry
          step={step}
          art="dots"
          count={12}
          kept={kept}
          title={t("auth.pause.title")}
          text={t("auth.pause.text", { minutes })}
        >
          <Actions>
            {canPasskey ? (
              <Big onClick={passkey}>
                <Fingerprint aria-hidden />
                {t("auth.signIn.passkey")}
              </Big>
            ) : null}
            <Side onClick={() => to("code")}>{t("auth.pause.code")}</Side>
            <Side variant="quiet" onClick={() => to("password")}>
              {t("auth.pause.back")}
            </Side>
          </Actions>
          <p className="text-sm text-pretty text-muted-foreground">{t("auth.pause.note")}</p>
        </Entry>
      )
    case "code":
      return (
        <Entry step={step} art="key" kept={kept} title={t("auth.code.title")} text={t("auth.code.text")}>
          <Form onSubmit={code}>
            <Field
              label={t("auth.code.label")}
              description={t("auth.code.hint")}
              error={error}
              className={bigField}
              data-first
            >
              <Input
                name="code"
                value={text}
                onChange={(e) => type(e.target.value)}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                maxLength={24}
                className={cn(bigInput, "font-mono tracking-wide")}
              />
            </Field>
            <Problem>{broken?.say}</Problem>
            <Actions>
              <Big type="submit" loading={busy}>
                {t("auth.action.continue")}
              </Big>
              <Side onClick={() => to("console")}>{t("auth.code.none")}</Side>
              {back}
            </Actions>
          </Form>
        </Entry>
      )
    case "console":
      return (
        <Entry step={step} art="console" kept={kept} title={t("auth.console.title")} text={t("auth.console.text")}>
          <Steps items={consoleSteps()} />
          <Actions>
            <Side onClick={() => to("code")}>{t("auth.console.found")}</Side>
            {back}
          </Actions>
        </Entry>
      )
    case "fresh":
      return <FreshPassword way={way} kept={kept} onDone={() => to("back")} onLate={() => to("late")} />
    case "late":
      return (
        <Entry step={step} art="key" off kept={kept} title={t("auth.late.title")} text={t("auth.late.text")}>
          <Actions>
            <Big onClick={() => to("code")}>{t("auth.late.again")}</Big>
            <Side onClick={() => to("console")}>{t("auth.code.none")}</Side>
            {back}
          </Actions>
        </Entry>
      )
    default:
      return (
        <InAgain
          kept={kept}
          onDone={(path) => {
            if (path) navigate(path, true)
            onDone()
          }}
        />
      )
  }
}

/** The page of the link that recover-link prints on the server. */
export function RecoverLink({
  passkeys,
  signedIn = false,
  onDone,
}: {
  passkeys: number
  signedIn?: boolean
  onDone: () => void
}) {
  const [state, setState] = useState<"checking" | "fresh" | "dead" | "failed" | "back" | "code" | "sign-in">("checking")
  const recheck = useCallback(() => setState("checking"), [])
  const token = useLinkToken(recheck)
  const [reloaded] = useState(signedIn && !token)
  const checking = state === "checking" && !(reloaded && !token)
  useEffect(() => {
    if (reloaded && !token) navigate("/", true)
  }, [reloaded, token])
  useEffect(() => {
    if (!checking) return undefined
    let gone = false
    setupCheck({ token, purpose: "recover" }).then(
      (r) => !gone && setState(r.ok ? "fresh" : "dead"),
      (e: unknown) =>
        !gone &&
        setState(isDead(e) || (e instanceof ApiError && e.status < 500 && e.status !== 429) ? "dead" : "failed"),
    )
    return () => {
      gone = true
    }
  }, [token, checking])
  const leave = (path = "/") => {
    navigate(path, true)
    onDone()
  }
  if (state === "checking") return <Entry step="checking" art="key" title={t("auth.checking")} />
  if (state === "failed")
    return (
      <Entry step="failed" art="key" off title={t("auth.off.title")}>
        <Big variant="neutral" onClick={() => setState("checking")}>
          {t("auth.off.try")}
        </Big>
      </Entry>
    )
  if (state === "fresh")
    return (
      <FreshPassword
        way={{ token }}
        kept={false}
        onDone={() => {
          window.history.replaceState(null, "", "/recover")
          setState("back")
        }}
        onLate={() => setState("dead")}
      />
    )
  if (state === "back") return <InAgain kept={false} onDone={leave} />
  if (state === "code") return <SignIn passkeys={passkeys} start="code" onDone={() => leave()} />
  if (state === "sign-in") return <SignIn passkeys={passkeys} onDone={() => leave()} />
  return (
    <Entry step="dead" art="console" title={t("auth.deadLink.title")} text={t("auth.deadLink.text")}>
      <Steps
        items={[
          t("auth.console.signIn"),
          <>
            <span>{t("auth.deadLink.make")}</span>
            <ServerCommand>{RECOVER_COMMAND}</ServerCommand>
          </>,
          openLink(t("auth.deadLink.open")),
        ]}
      />
      <Actions>
        <Side onClick={() => setState("code")}>{t("auth.pause.code")}</Side>
        <Side variant="quiet" onClick={() => setState("sign-in")}>
          {t("auth.action.backToSignIn")}
        </Side>
      </Actions>
    </Entry>
  )
}
