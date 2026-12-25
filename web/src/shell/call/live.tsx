import {
  CallAction,
  CallActions,
  CallSound,
  CallToggle,
  cn,
  Dialpad,
  formatDuration,
  Input,
  TextButton,
} from "@popcan/ui"
import { Captions as CaptionsIcon, Circle, Grip, Keyboard, Mic, MicOff, Pause, PhoneOff } from "lucide-react"
import { useRef, useState, type FormEvent } from "react"
import { callsNotice, settingsList } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { MAX_SAY, type Call, type OpenWait } from "../../lib/call-wire"
import type { PhoneClient, PhoneSnapshot } from "../../lib/phone"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { settingsPath } from "../../pages/settings/map"
import { Captions, captionsOf } from "./captions"
import { GiveCode } from "./code"
import { problemText, recordingState, speechProblem, type RecordingState } from "./model"
import { Corner, Dismiss, Face, Head, nameOf, Say, Smaller, Timer, type CallProps } from "./parts"

type Panel = "keys" | "say"

export const solid =
  "bg-foreground text-background not-disabled:not-aria-disabled:hover:bg-foreground not-disabled:not-aria-disabled:hover:text-background"
const ending =
  "bg-danger-soft text-danger not-disabled:not-aria-disabled:hover:bg-danger-soft not-disabled:not-aria-disabled:hover:text-danger"

/** The call this browser is in, while its sound works. */
export function LiveCall({
  client,
  snapshot,
  call,
  line,
  small,
  back,
  wait,
  given,
  onGiven,
  onSmall,
}: CallProps & { back: boolean; wait?: OpenWait; given: boolean; onGiven: () => void }) {
  const [panel, setPanel] = useState<Panel>()
  const [hidden, setHidden] = useState(false)
  const settings = useQuery("card:settings", () => settingsList())
  const can = (a: Call["may"][number]) => call.may.includes(a)
  const rec = recordingState(call)
  const { lines, problem } = captionsOf(snapshot, call)
  const captions =
    lines.length > 0 ||
    problem !== undefined ||
    settings.data?.find((s) => s.key === "calls.captions")?.value === "true"
  const shows = captions && !hidden && panel !== "keys"
  const name = nameOf({ ...call, wait: undefined })
  const title = call.wait && !call.name && !call.number ? t("callcard.code.title") : name
  const status = <Status call={call} rec={rec} back={back} small={small} line={line} clockMs={snapshot.clockMs} />
  const hangUp = () => client.hangup(call.id)
  if (small)
    return (
      <Head
        face={<Face call={call} />}
        name={title}
        status={status}
        onOpen={() => onSmall(false)}
        end={
          <>
            <Corner
              label={call.muted ? t("callcard.unmute") : t("callcard.mute")}
              disabled={!can("mute")}
              onClick={() => client.mute(call.id, !call.muted)}
              className={call.muted ? solid : "bg-hover text-foreground"}
            >
              {call.muted ? <MicOff aria-hidden /> : <Mic aria-hidden />}
            </Corner>
            <Corner label={t("callcard.hangUp")} onClick={hangUp} className={ending}>
              <PhoneOff aria-hidden />
            </Corner>
          </>
        }
      />
    )
  const toggle = (next: Panel) => setPanel((p) => (p === next ? undefined : next))
  return (
    <>
      <Head face={<Face call={call} />} name={title} status={status} end={<Smaller onClick={() => onSmall(true)} />} />
      <Refused client={client} code={snapshot.error} />
      <RecordingNote client={client} call={call} rec={rec} />
      {shows && <Captions call={call} snapshot={snapshot} />}
      {panel === "keys" && <Keys held={call.held} onDigit={(d) => client.digit(call.id, d)} disabled={!can("keys")} />}
      {panel === "say" && <Speak client={client} snapshot={snapshot} call={call} />}
      {wait?.for === "agent" && <GiveCode wait={wait} call={call.id} given={given} onGiven={onGiven} />}
      <div role="group" aria-label={t("callcard.controls")} className="flex min-w-0">
        <CallToggle
          label={t("callcard.mute")}
          on={call.muted}
          disabled={!can("mute")}
          icon={call.muted ? <MicOff /> : <Mic />}
          onClick={() => client.mute(call.id, !call.muted)}
        />
        <CallToggle
          label={t("callcard.hold")}
          on={call.held}
          disabled={!can("hold")}
          icon={<Pause />}
          onClick={() => client.hold(call.id, !call.held)}
        />
        <CallToggle label={t("callcard.keypad")} on={panel === "keys"} icon={<Grip />} onClick={() => toggle("keys")} />
        <CallToggle
          label={t("callcard.type")}
          on={panel === "say"}
          disabled={!can("say")}
          icon={<Keyboard />}
          onClick={() => toggle("say")}
        />
        {captions && (
          <CallToggle
            label={t("callcard.captions.label")}
            on={shows}
            icon={<CaptionsIcon />}
            onClick={() => {
              setHidden(shows)
              if (!shows && panel === "keys") setPanel(undefined)
            }}
          />
        )}
        <CallToggle
          label={t("callcard.record.label")}
          tone="danger"
          on={rec.runs || rec.tells}
          disabled={!can("record")}
          icon={<Circle className={cn(rec.runs && "fill-current")} />}
          onClick={() => client.record(call.id, call.recording === "off")}
        />
      </div>
      <CallActions>
        <CallAction variant="danger-ghost" onClick={hangUp}>
          <PhoneOff aria-hidden />
          {t("callcard.hangUp")}
        </CallAction>
      </CallActions>
    </>
  )
}

export function Refused({ client, code }: { client: PhoneClient; code: PhoneSnapshot["error"] }) {
  if (!code || speechProblem(code)) return null
  return (
    <div className="flex min-w-0 items-center gap-2 ps-1">
      <p role="alert" className="min-w-0 flex-1 text-sm text-pretty text-danger">
        {t(problemText(code))}
      </p>
      <Dismiss onClick={() => client.clearError()} />
    </div>
  )
}

function word(call: Call, rec: RecordingState, back: boolean, small: boolean): string | undefined {
  if (back) return t("callcard.soundBack")
  if (call.held) return t("callcard.onHold")
  if (rec.runs) return t(call.muted && !small ? "callcard.record.muted" : "callcard.record.on")
  if (rec.tells) return t(small ? "callcard.record.plays" : "callcard.record.telling")
  if (rec.untold) return t("callcard.record.fail")
  return call.muted ? t("callcard.muted") : undefined
}

function Status({
  call,
  rec,
  back,
  small,
  line,
  clockMs,
}: {
  call: Call
  rec: RecordingState
  back: boolean
  small: boolean
  line: string
  clockMs: number
}) {
  const says = word(call, rec, back, small)
  return (
    <span className="flex min-w-0 items-center gap-1.5 tabular-nums">
      {call.held ? null : rec.runs ? (
        <span aria-hidden className="size-2 shrink-0 animate-live-pulse rounded-full bg-danger" />
      ) : (
        <CallSound />
      )}
      <span role="status" className={cn("min-w-0 truncate", !says && "sr-only")}>
        {says ?? t("callcard.onCall")}
      </span>
      <Timer since={call.answered} clockMs={clockMs} />
      {!says && !small && <span className="min-w-0 truncate">{t("callcard.onLine", { line })}</span>}
    </span>
  )
}

function Phrase() {
  const q = useQuery("card:notice", () => callsNotice())
  const n = q.data
  if (!n) return null
  const words = n.phrases.find((p) => p.language === n.language)?.[n.kind]
  if (!n.own && !words) return null
  return (
    <p dir="auto" className="text-base text-pretty">
      {n.own ? t("callcard.record.own") : `“${words}”`}
    </p>
  )
}

function RecordingNote({ client, call, rec }: { client: PhoneClient; call: Call; rec: RecordingState }) {
  if (rec.tells)
    return (
      <div role="status" className="grid animate-fade-in gap-1 px-1">
        <Phrase />
        <p className="text-sm text-pretty text-muted-foreground">
          {call.held ? t("callcard.record.waitsHold") : rec.runs ? t("callcard.record.now") : t("callcard.record.next")}
        </p>
      </div>
    )
  if (rec.untold && rec.runs)
    return (
      <div className="flex min-w-0 items-center gap-3 ps-1">
        <p role="status" className="min-w-0 flex-1 text-sm text-pretty">
          {t("callcard.record.untold")}
        </p>
        {call.may.includes("record") && (
          <CallAction className="flex-none" onClick={() => client.record(call.id, false)}>
            {t("callcard.record.stop")}
          </CallAction>
        )}
      </div>
    )
  if (rec.untold)
    return (
      <div role="status" className="px-1 text-sm text-pretty text-muted-foreground">
        {t("callcard.record.failAbout")}{" "}
        {call.may.includes("record") && (
          <TextButton onClick={() => client.record(call.id, true)}>{t("callcard.tryAgain")}</TextButton>
        )}
      </div>
    )
  return call.recording === "paused" ? <Say>{t("callcard.record.held")}</Say> : null
}

function Keys({ held, disabled, onDigit }: { held: boolean; disabled: boolean; onDigit: (digit: string) => void }) {
  const [sent, setSent] = useState("")
  return (
    <div className="grid animate-fade-in gap-2">
      <p
        role="status"
        dir={sent ? "ltr" : "auto"}
        className={cn(
          "min-h-6 truncate text-center tabular-nums",
          sent ? "text-md tracking-[0.2em]" : "text-sm text-muted-foreground",
        )}
      >
        {sent ? sent.slice(-18) : held ? t("callcard.keys.held") : t("callcard.keys.hint")}
      </p>
      <Dialpad
        {...kitProps.dialpad}
        disabled={disabled}
        className="gap-x-3 [&_[data-slot=dialpad-key]]:bg-hover [&_[data-slot=dialpad-key]]:shadow-none"
        onDigit={(digit) => {
          setSent((old) => old + digit)
          onDigit(digit)
        }}
      />
    </div>
  )
}

function Speak({ client, snapshot, call }: { client: PhoneClient; snapshot: PhoneSnapshot; call: Call }) {
  const [text, setText] = useState("")
  const [said, setSaid] = useState("")
  const field = useRef<HTMLInputElement>(null)
  const problem = speechProblem(snapshot.error)
  if (problem === "speakUnset" || problem === "speakCloud")
    return (
      <div role="status" className="animate-fade-in px-1 text-sm text-pretty text-muted-foreground">
        {problem === "speakUnset" ? t("callcard.say.unset") : t("callcard.say.cloud")}{" "}
        <TextButton onClick={() => navigate(settingsPath("agents/models"))}>{t("callcard.say.open")}</TextButton>
      </div>
    )
  const failed = problem === "speakFailed"
  const send = (e: FormEvent) => {
    e.preventDefault()
    const words = text.trim() || (failed ? said : "")
    client.clearError()
    if (!client.say(call.id, words)) return
    setSaid(words)
    setText("")
    field.current?.focus()
  }
  return (
    <form onSubmit={send} className="grid animate-fade-in gap-2">
      <p
        role="status"
        className={cn("px-1 text-sm text-pretty text-muted-foreground [overflow-wrap:anywhere]", !said && "sr-only")}
      >
        {failed ? t("callcard.say.failed") : said && t("callcard.say.said", { text: said })}
      </p>
      <div className="flex min-w-0 gap-2">
        <Input
          ref={field}
          aria-label={t("callcard.say.field")}
          placeholder={failed ? said : t("callcard.say.placeholder")}
          dir="auto"
          value={text}
          maxLength={MAX_SAY}
          disabled={!call.may.includes("say")}
          onChange={(e) => setText(e.target.value)}
          className="min-h-11 min-w-0 flex-1 rounded-full px-1.5"
        />
        <CallAction type="submit" className="flex-none" disabled={call.held || (!text.trim() && !failed)}>
          {t("callcard.say.send")}
        </CallAction>
      </div>
    </form>
  )
}

const FULL_MS = 20_000

/** The own call without its sound: it comes back by itself, or waits for a press. */
export function QuietCall({
  client,
  snapshot,
  call,
  silent,
  micText,
}: Pick<CallProps, "client" | "snapshot" | "call"> & { silent: boolean; micText?: string }) {
  const now = useNow(1000) + snapshot.clockMs
  const left = call.until ? Math.max(0, call.until - now) : undefined
  return (
    <>
      <Head
        face={
          <Face
            call={call}
            {...(silent || left === undefined ? {} : { ring: "left" as const, left: left / FULL_MS })}
          />
        }
        name={nameOf(call)}
        status={<span role="status">{silent ? t("callcard.silent.title") : t("callcard.lost.title")}</span>}
        detail={silent || left === undefined ? undefined : t("callcard.lost.left", { seconds: Math.ceil(left / 1000) })}
      />
      <Say>{silent ? (micText ?? t("callcard.silent.about")) : t("callcard.lost.about")}</Say>
      <CallActions>
        <CallAction variant="danger-ghost" onClick={() => client.hangup(call.id)}>
          <PhoneOff aria-hidden />
          {t("callcard.hangUp")}
        </CallAction>
        {silent && (
          <CallAction variant="neutral" className="flex-[1.4]" onClick={() => void client.reconnect(call.id)}>
            {t("callcard.silent.action")}
          </CallAction>
        )}
      </CallActions>
    </>
  )
}

export const lasted = (c: Call): string | undefined =>
  c.answered && c.ended && c.ended > c.answered
    ? t("callcard.lasted", { time: formatDuration((c.ended - c.answered) / 1000) })
    : undefined
