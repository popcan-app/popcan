import { CallAction, CallActions, CallFace, CallSound, cn, formatDuration, Input, TextButton } from "@popcan/ui"
import { KeyRound } from "lucide-react"
import { useId, useState, type FormEvent } from "react"
import { callsWaitsClose, callsWaitsCode, callsWaitsList, type WaitCall } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, errorText } from "../../lib/act"
import type { Call, OpenWait } from "../../lib/call-wire"
import type { PhoneClient, PhoneSnapshot } from "../../lib/phone"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { goodCode } from "../../pages/calls/call-waits-model"
import { Captions } from "./captions"
import { Dismiss, Head, NumberToCopy, Say, Smaller } from "./parts"

/** What the list of waits knows of a call: its number, which the call itself does not carry. */
function useWaited(call: Call): WaitCall | undefined {
  const q = useQuery(`card:waits:${call.id}:${call.state}`, () => callsWaitsList())
  return q.data?.items.find((w) => w.id === call.wait)?.calls.find((c) => c.call === call.id)
}

export function GiveCode({
  wait,
  call,
  given,
  onGiven,
}: {
  wait: OpenWait
  call: string
  given: boolean
  onGiven: () => void
}) {
  const [code, setCode] = useState("")
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const rule = useId()
  if (given)
    return (
      <Say role="status">
        {wait.site ? t("callcard.code.givenSite", { site: wait.site }) : t("callcard.code.given")}
      </Say>
    )
  const bare = code.replaceAll(/[ -]/g, "")
  const good = goodCode(code)
  const wrong = !good && bare !== "" && (tried || bare.length > 12 || /[^0-9A-Za-z]/.test(bare))
  const label = wait.site ? t("callcard.code.field", { site: wait.site }) : t("callcard.code.fieldTask")
  const give = (e: FormEvent) => {
    e.preventDefault()
    if (!good) return setTried(true)
    setBusy(true)
    setError(undefined)
    callsWaitsCode({ id: wait.id }, { code, call })
      .then(onGiven)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  const says = wrong ? t("callcard.code.bad") : error
  return (
    <form onSubmit={give} autoComplete="off" className="grid gap-1.5">
      <div className="flex min-w-0 gap-2">
        <Input
          aria-label={label}
          aria-invalid={wrong || undefined}
          aria-describedby={says ? rule : undefined}
          placeholder={label}
          dir="ltr"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          autoComplete="off"
          maxLength={30}
          value={code}
          onBlur={() => setTried(true)}
          onChange={(e) => {
            setTried(false)
            setError(undefined)
            setCode(e.target.value)
          }}
          className={cn("min-h-11 min-w-0 flex-1 rounded-full px-1.5 tabular-nums", code && "text-md tracking-wider")}
        />
        <CallAction
          type="submit"
          variant={good ? "neutral" : "ghost"}
          className="flex-none"
          loading={busy}
          disabled={!bare}
        >
          {t("callcard.code.give")}
        </CallAction>
      </div>
      <p
        id={rule}
        role="status"
        className={cn("px-1 text-sm", error ? "text-danger" : "text-muted-foreground", !says && "sr-only")}
      >
        {says}
      </p>
    </form>
  )
}

/** A call that came to a wait for a code, while it lasts and after it. */
export function CodeCall({
  client,
  snapshot,
  call,
  wait,
  line,
  given,
  small,
  onGiven,
  onSmall,
  onClose,
}: {
  client: PhoneClient
  snapshot: PhoneSnapshot
  call: Call
  wait: OpenWait | undefined
  line: string
  given: boolean
  small: boolean
  onGiven: () => void
  onSmall: (small: boolean) => void
  onClose: () => void
}) {
  const now = useNow(1000) + snapshot.clockMs
  const waited = useWaited(call)
  const own = wait?.for !== "agent"
  const over = wait !== undefined && now >= wait.until
  const live = call.state !== "ended"
  const listening = snapshot.hearing === call.id
  const open = !given && !over
  const left = formatDuration(wait ? (wait.until - now) / 1000 : 0)
  const icon = <CallFace name="" icon={<KeyRound aria-hidden />} />
  const title = t("callcard.code.title")
  const can = (a: Call["may"][number]) => call.may.includes(a)
  const busy = snapshot.pending !== undefined
  const close = () => {
    if (listening) client.stopListening()
    onClose()
  }
  const stop = () => {
    if (live && can("hangup")) client.hangup(call.id)
    if (wait) void attempt(() => callsWaitsClose({ id: wait.id }))
    close()
  }
  const sound = listening && <CallSound />
  if (small && live && open)
    return (
      <Head
        face={icon}
        name={own ? title : wait.site ? t("callcard.code.field", { site: wait.site }) : t("callcard.code.fieldTask")}
        onOpen={() => onSmall(false)}
        status={
          <span className="flex items-center gap-1.5 tabular-nums">
            {sound}
            <span>{t(listening ? "callcard.code.leftHearing" : "callcard.code.left", { time: left })}</span>
          </span>
        }
      />
    )
  const status = given
    ? t("callcard.code.given")
    : over && !live
      ? t("callcard.code.over")
      : !live
        ? t("callcard.code.late")
        : listening
          ? t("callcard.code.hearing")
          : call.state === "ringing"
            ? t("callcard.code.ringing")
            : own
              ? t("callcard.code.answeredOwn", { line })
              : t("callcard.code.answered")
  return (
    <>
      <Head
        face={icon}
        name={title}
        status={
          <span className="flex items-center gap-1.5">
            {sound}
            <span role="status" className="min-w-0">
              {status}
            </span>
          </span>
        }
        detail={
          waited && (open || own) ? (
            waited.number ? (
              <NumberToCopy number={waited.number} />
            ) : (
              t("callcard.code.hidden")
            )
          ) : undefined
        }
        end={live && open ? <Smaller onClick={() => onSmall(true)} /> : <Dismiss onClick={close} />}
      />
      {listening && <Captions call={call} snapshot={snapshot} />}
      {wait && !own && !over && !given && <GiveCode wait={wait} call={call.id} given={given} onGiven={onGiven} />}
      {live && (can("take") || can("listen") || listening) && (
        <CallActions>
          {can("take") && (
            <CallAction disabled={busy} onClick={() => void client.take(call.id)}>
              {t("callcard.takeOver")}
            </CallAction>
          )}
          {listening ? (
            <CallAction onClick={() => client.stopListening()}>{t("callcard.stopListening")}</CallAction>
          ) : (
            can("listen") && (
              <CallAction variant="neutral" disabled={busy} onClick={() => void client.listen(call.id)}>
                {t("callcard.listen")}
              </CallAction>
            )
          )}
        </CallActions>
      )}
      {!live && open && (
        <CallActions>
          <CallAction onClick={onClose}>{own ? t("callcard.code.close") : t("callcard.code.missed")}</CallAction>
        </CallActions>
      )}
      {open && wait && (
        <div className="flex min-w-0 items-center justify-between gap-3 px-1 text-sm text-muted-foreground">
          <span className="tabular-nums">
            {t(live ? "callcard.code.left" : "callcard.code.leftLate", { time: left })}
          </span>
          <TextButton className="max-md:min-h-11" onClick={stop}>
            {t("callcard.code.stop")}
          </TextButton>
        </div>
      )}
    </>
  )
}
