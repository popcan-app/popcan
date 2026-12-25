import {
  Button,
  cn,
  Dialog,
  DialogContent,
  Empty,
  Field,
  Input,
  Progress,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
} from "@popcan/ui"
import { Check, Ear, Pause, Play } from "lucide-react"
import { useState, type FormEvent, type ReactNode } from "react"
import {
  callsWaitsClose,
  callsWaitsCode,
  callsWaitsOpen,
  type CallWait,
  type NumbersLine,
  type WaitCall,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import type { WaitMode } from "../../lib/call-wire"
import { clock } from "../../lib/format"
import { usePhone } from "../../shell/phone"
import { shortLabel } from "../numbers/numbers-model"
import { dialogTouch, Digits, Quiet, Soft, span, touch } from "./bits"
import { goodCode } from "./call-waits-model"
import { lineOptions } from "./dialogs"
import { useCallPlayer, type OnePlayer } from "./player"
import { isExtension, waitTitle, waitView, type WaitView } from "./recent-model"

export const MOST_WAITS = 16
const WHOLE_WAIT = 600

const bigNumber = "text-[1.625rem] md:text-[2.125rem]"
const lead = "max-w-95 text-base text-pretty text-muted-foreground"
const heights = [38, 64, 90, 52, 76, 100, 60, 84, 46, 70, 34]

function Level() {
  return (
    <span aria-hidden className="flex h-16 items-center gap-1.5">
      {heights.map((height, i) => (
        <span
          key={height}
          className="w-1.5 animate-live-pulse rounded-full bg-ok"
          style={{ height: `${height}%`, animationDelay: `${i * 130}ms` }}
        />
      ))}
    </span>
  )
}

function Left({ left, children }: { left: number; children?: ReactNode }) {
  return (
    <p className={lead}>
      {children} {left > 0 && <span className="tabular-nums">{t("callsp.wait.left", { time: span(left) })}</span>}
    </p>
  )
}

function CodeForm({ wait, main, onGiven }: { wait: CallWait; main: boolean; onGiven: () => void }) {
  const [code, setCode] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const good = goodCode(code)
  const give = (e: FormEvent) => {
    e.preventDefault()
    if (!good || busy) return
    setBusy(true)
    setError(undefined)
    callsWaitsCode({ id: wait.id }, { code })
      .then(onGiven)
      .catch((err: unknown) =>
        setError(
          err instanceof ApiError && (err.status === 404 || err.status === 409)
            ? t("callsp.wait.code.over")
            : errorText(err),
        ),
      )
      .finally(() => setBusy(false))
  }
  return (
    <form autoComplete="off" onSubmit={give} className="grid w-full max-w-80 gap-3">
      <Field
        label={wait.site ? t("callsp.wait.code.for", { site: wait.site }) : t("callsp.wait.code.forTask")}
        error={error}
        className="text-center"
      >
        <Input
          dir="ltr"
          autoComplete="off"
          maxLength={30}
          value={code}
          onChange={(e) => setCode(e.target.value)}
          className="min-h-14 rounded-2xl [&_input]:text-center [&_input]:font-mono [&_input]:text-2xl [&_input]:tracking-[0.2em]"
        />
      </Field>
      <Button
        type="submit"
        variant={main ? "neutral" : "ghost"}
        size="lg"
        loading={busy}
        disabled={!good}
        className={cn(!main && "bg-hover", touch)}
      >
        {t("callsp.wait.code.send")}
      </Button>
    </form>
  )
}

function PlayCall({ call, player }: { call: WaitCall; player: OnePlayer }) {
  const time = clock(Math.floor(call.at / 1000))
  return (
    <Button
      variant="ghost"
      aria-label={player.playing ? t("callsp.wait.calls.pause") : t("callsp.wait.calls.play", { time })}
      loading={player.loading}
      className={cn("tabular-nums", touch)}
      onClick={player.toggle}
    >
      {player.playing ? <Pause aria-hidden /> : <Play aria-hidden />}
      {span(player.started ? player.position : call.seconds)}
    </Button>
  )
}

function Calls({ calls }: { calls: readonly WaitCall[] }) {
  const playerOf = useCallPlayer()
  if (calls.length === 0) return null
  return (
    <section aria-labelledby="wait-calls" className="w-full max-w-110 min-w-0 pt-2 text-start">
      <h3 id="wait-calls" className="pb-1 text-xs font-medium text-muted-foreground">
        {t("callsp.wait.callsTitle")}
      </h3>
      <ul className="divide-y divide-border">
        {calls.map((call) => (
          <li key={call.call} className="flex min-h-12 min-w-0 items-center gap-3">
            <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
              {clock(Math.floor(call.at / 1000))}
            </span>
            <span className="min-w-0 flex-1 text-sm">
              {call.number ? (
                <Digits value={call.number} label={t("callsp.wait.copyNumber")} />
              ) : (
                t("callsp.wait.hiddenNumber")
              )}
            </span>
            {call.recorded ? (
              <PlayCall call={call} player={playerOf(call.call, true)} />
            ) : (
              <span className="shrink-0 text-xs text-muted-foreground">
                {call.answered ? t("callsp.wait.calls.notRecorded") : t("callsp.wait.calls.notAnswered")}
              </span>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function Live({ wait, view, now }: { wait: CallWait; view: WaitView; now: number }) {
  const { snapshot, listen, stopListening, take } = usePhone()
  const { live, phase } = view
  if (!live) return null
  const ringing = phase === "ringing"
  const listening = phase === "listening"
  const may = snapshot.calls.find((c) => c.id === live.call)?.may ?? []
  const busy = snapshot.pending !== undefined
  const seconds = live.answersAt === undefined ? 0 : Math.max(0, Math.ceil((live.answersAt - now) / 1000))
  return (
    <>
      {listening && <Level />}
      <div className="grid min-w-0 justify-items-center gap-2">
        {live.number ? (
          <Digits
            value={live.number}
            label={t("callsp.wait.copyNumber")}
            className={cn("font-medium tracking-tight", ringing ? bigNumber : "text-lg")}
          />
        ) : (
          <p className="text-lg font-medium">{t("callsp.wait.hiddenNumber")}</p>
        )}
        {ringing ? (
          <p className={lead}>
            {live.number && wait.mode !== "voice" && t("callsp.wait.ring.inNumber")}{" "}
            {live.answersAt !== undefined && (
              <span className="tabular-nums">{t("callsp.wait.ring.answers", { seconds })}</span>
            )}
          </p>
        ) : (
          <div className={lead}>
            <p>
              {phase === "taken"
                ? t("callsp.wait.live.taken")
                : listening
                  ? t("callsp.wait.live.listening")
                  : t("callsp.wait.live.answered")}
            </p>
            <p className="pt-1 text-sm tabular-nums">{span((now - live.at) / 1000)}</p>
          </div>
        )}
      </div>
      {!ringing && phase !== "taken" && (listening || may.length > 0) && (
        <div className="grid justify-items-center gap-2">
          <div className="flex flex-wrap justify-center gap-2">
            {listening ? (
              <Button variant="ghost" size="lg" className={cn("bg-hover", touch)} onClick={stopListening}>
                {t("callsp.dock.stopListening")}
              </Button>
            ) : (
              may.includes("listen") && (
                <Button variant="neutral" size="lg" className={touch} disabled={busy} onClick={() => listen(live.call)}>
                  <Ear aria-hidden />
                  {t("callsp.dock.listen")}
                </Button>
              )
            )}
            {may.includes("take") && (
              <Button variant="ghost" size="lg" className={touch} disabled={busy} onClick={() => take(live.call)}>
                {t("callsp.wait.take")}
              </Button>
            )}
          </div>
          {may.includes("take") && <Quiet>{t("callsp.wait.takeNote")}</Quiet>}
        </div>
      )}
      {wait.for === "owner" && listening && <Quiet className="max-w-90 text-pretty">{t("callsp.wait.ownNote")}</Quiet>}
    </>
  )
}

const nextCall = {
  unknown: "callsp.wait.next.unknown",
  voice: "callsp.wait.next.voice",
  number: "callsp.wait.next.number",
} as const

function Body({
  wait,
  view,
  line,
  now,
}: {
  wait: CallWait
  view: WaitView
  line: NumbersLine | undefined
  now: number
}) {
  const { phase, left, digits } = view
  switch (phase) {
    case "sent":
      return (
        <>
          <span className="grid size-14 place-items-center rounded-full bg-ok-soft text-ok">
            <Check aria-hidden className="size-6" />
          </span>
          <p className={lead}>
            {wait.site ? t("callsp.wait.sent.site", { site: wait.site }) : t("callsp.wait.sent.task")}
          </p>
          {left > 0 && <Left left={left}>{t("callsp.wait.sent.others")}</Left>}
        </>
      )
    case "ringing":
    case "in":
    case "listening":
    case "taken":
      return <Live wait={wait} view={view} now={now} />
    case "over":
    case "none":
      return (
        <p className={lead}>
          {t("callsp.wait.over.waited", { line: line ? shortLabel(line) : wait.line })}{" "}
          {phase === "over" ? t("callsp.wait.over.again") : t("callsp.wait.over.refuse")}
        </p>
      )
    case "number":
      return (
        <>
          <Digits
            value={digits ?? ""}
            label={t("callsp.wait.copyNumber")}
            className={cn("font-medium tracking-tight", bigNumber)}
          />
          <Left left={left}>{wait.for === "agent" ? t("callsp.wait.number.task") : t("callsp.wait.number.own")}</Left>
        </>
      )
    case "maybe":
      return (
        <>
          <Digits
            value={digits ?? ""}
            label={t("callsp.wait.copyNumber")}
            className={cn("font-medium tracking-tight", bigNumber)}
          />
          <Left left={left}>
            {wait.for === "agent" && left > 0 ? t("callsp.wait.number.maybeTask") : t("callsp.wait.number.maybeOwn")}
          </Left>
        </>
      )
    case "hidden":
      return <Left left={left}>{t("callsp.wait.number.none")}</Left>
    case "ended":
      return <Left left={left}>{t("callsp.wait.ended.text")}</Left>
    default:
      return (
        <>
          <p className="text-6xl font-medium tracking-tighter tabular-nums">
            <span className="sr-only">{t("callsp.wait.timeLeft")} </span>
            {span(left)}
          </p>
          <Progress
            value={Math.min(100, (left / WHOLE_WAIT) * 100)}
            label={t("callsp.wait.timeLeft")}
            className="w-48"
          />
          <p className={lead}>{t(nextCall[wait.mode])}</p>
          {line && (
            <div className="grid min-w-0 justify-items-center gap-0.5">
              <Quiet>{isExtension(line) ? t("callsp.wait.extension") : t("callsp.wait.give")}</Quiet>
              <Digits value={line.number} label={t("callsp.wait.copyOwn")} className="text-lg font-medium" />
            </div>
          )}
        </>
      )
  }
}

/** A wait, large. `now` is the server's time. */
export function WaitLarge({
  wait,
  line,
  now,
  onChanged,
  onClose,
  onAgain,
}: {
  wait: CallWait
  line: NumbersLine | undefined
  now: number
  onChanged: () => void
  onClose: () => void
  onAgain: (wait: CallWait) => void
}) {
  const { snapshot } = usePhone()
  const [another, setAnother] = useState<number>()
  const given = wait.given !== another ? wait.given : undefined
  const view = waitView({ ...wait, given }, now, snapshot.calls, snapshot.hearing)
  const { phase, left, live, digits } = view
  const over = left <= 0 && !live
  const has = live ? given !== undefined && live.given : given !== undefined
  const askCode = wait.for === "agent" && !has && !over
  const calls = wait.calls.filter((c) => c.state === "ended" && (digits === undefined || c.number !== digits))
  const place = {
    line: line ? shortLabel(line) : wait.line,
    task: wait.task?.title ?? "",
  }
  const stop = () =>
    void attempt(() =>
      callsWaitsClose({ id: wait.id })
        .catch((e: unknown) => {
          if (!(e instanceof ApiError && e.status === 404)) throw e
        })
        .then(() => {
          onChanged()
          onClose()
        }),
    )
  const again = () => void attempt(() => callsWaitsOpen({ again: wait.id }).then(onAgain))
  return (
    <div className="h-full min-h-0 overflow-y-auto">
      <div className="mx-auto grid min-h-full max-w-140 min-w-0 content-center justify-items-center gap-6 px-5 py-10 text-center *:min-w-0 *:max-w-full">
        <div className="grid gap-1.5">
          <h2 className="text-xl font-medium tracking-tight md:text-2xl" aria-live="polite">
            {waitTitle(phase)}
          </h2>
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {wait.task ? t("callsp.wait.place.task", place) : t("callsp.wait.place.line", place)}
            {wait.from && `, ${t("callsp.wait.place.from", { number: wait.from })}`}
          </p>
        </div>
        <Body wait={wait} view={view} line={line} now={now} />
        {askCode && (
          <CodeForm
            wait={wait}
            main={phase === "listening" || phase === "ended" || phase === "maybe"}
            onGiven={() => {
              setAnother(undefined)
              onChanged()
            }}
          />
        )}
        {live && has && wait.for === "agent" && (
          <p role="status" className="text-sm font-medium">
            {t("callsp.wait.view.sent")}
          </p>
        )}
        <Calls calls={calls} />
        {over ? (
          <div className="flex flex-wrap justify-center gap-2">
            {phase !== "sent" && (
              <Button variant="neutral" size="lg" className={touch} onClick={again}>
                {t("callsp.wait.again")}
              </Button>
            )}
            <Button variant="ghost" size="lg" className={touch} onClick={stop}>
              {t("callsp.wait.done")}
            </Button>
          </div>
        ) : (
          <div className="grid justify-items-center gap-1">
            <div className="flex flex-wrap justify-center gap-2">
              {(phase === "sent" || (live && has)) && (
                <Soft onClick={() => setAnother(wait.given)}>{t("callsp.wait.code.another")}</Soft>
              )}
              <Button variant="ghost" className={touch} onClick={stop}>
                {t("callsp.wait.stopAction")}
              </Button>
            </div>
            {live && wait.mode !== "number" && phase !== "ringing" && (
              <Quiet>{phase === "taken" ? t("callsp.wait.stop.keeps") : t("callsp.wait.stop.ends")}</Quiet>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

export function WaitGone({ onClose }: { onClose: () => void }) {
  return (
    <Empty
      className="grid h-full content-center"
      title={t("callsp.wait.gone.title")}
      description={t("callsp.wait.gone.description")}
      action={
        <Soft className="mt-2" onClick={onClose}>
          {t("callsp.recent.back")}
        </Soft>
      }
    />
  )
}

const modes: readonly WaitMode[] = ["unknown", "voice", "number"]

function waitProblem(err: unknown, from: string): string {
  if (err instanceof ApiError && err.status === 429) return t("callsp.wait.full")
  if (err instanceof ApiError && err.status === 422 && from) return t("callsp.wait.from.invalid")
  return errorText(err)
}

export function WaitDialog({
  lines,
  first,
  outgoing,
  full,
  onClose,
  onOpened,
}: {
  /** The lines that can take a call. */
  lines: readonly NumbersLine[]
  /** The line to begin with */
  first?: string
  outgoing?: string
  full: boolean
  onClose: () => void
  onOpened: (wait: CallWait) => void
}) {
  const [line, setLine] = useState(
    (lines.find((l) => l.id === first) ?? lines.find((l) => l.id === outgoing) ?? lines[0])?.id ?? "",
  )
  const [mode, setMode] = useState<WaitMode>("unknown")
  const [from, setFrom] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const number = from.trim()
  const start = (e: FormEvent) => {
    e.preventDefault()
    if (busy || full || !line) return
    setBusy(true)
    setError(undefined)
    callsWaitsOpen({ line, mode, from: number || undefined })
      .then(onOpened)
      .catch((err: unknown) => {
        setBusy(false)
        setError(waitProblem(err, number))
      })
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={dialogTouch}
        title={t("callsp.wait.new.title")}
        description={t("callsp.wait.new.text")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button type="submit" form="new-wait" variant="neutral" loading={busy} disabled={full || !line}>
              {t("callsp.wait.start")}
            </Button>
          </>
        }
      >
        <form id="new-wait" autoComplete="off" onSubmit={start} className="grid min-w-0 gap-5 pt-2">
          <Field label={t("callsp.wait.mode.label")}>
            <RadioGroup
              value={mode}
              onValueChange={(v) => setMode(modes.find((m) => m === v) ?? "unknown")}
              className="gap-3"
            >
              {modes.map((m) => (
                <RadioGroupItem
                  key={m}
                  value={m}
                  label={t(`callsp.wait.mode.${m}`)}
                  description={t(`callsp.wait.mode.${m}Text`)}
                />
              ))}
            </RadioGroup>
          </Field>
          <div className="grid min-w-0 gap-4 sm:grid-cols-2">
            <Field label={t("callsp.trunk.field.line")}>
              <SettingsSelect
                label={t("callsp.trunk.field.line")}
                value={line}
                onValueChange={setLine}
                options={lineOptions(lines)}
                className={cn("w-full max-w-none", touch)}
              />
            </Field>
            <Field label={t("callsp.wait.new.from")}>
              <Input
                dir="ltr"
                maxLength={64}
                value={from}
                onChange={(e) => {
                  setFrom(e.target.value)
                  setError(undefined)
                }}
                className={touch}
              />
            </Field>
          </div>
          <ErrorLine text={error} />
          <Quiet>{full ? t("callsp.wait.full") : t("callsp.wait.new.note")}</Quiet>
        </form>
      </DialogContent>
    </Dialog>
  )
}
