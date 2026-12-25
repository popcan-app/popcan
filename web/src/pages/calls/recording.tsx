import { Button, cn, IconButton, TextButton } from "@popcan/ui"
import { Pause, Play } from "lucide-react"
import { useMemo, useState } from "react"
import { callsTranscript, type CallMedia, type TranscriptBrief, type TranscriptPart } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { Quiet, span } from "./bits"
import { callSides, type CallSide } from "./calls-model"
import type { OnePlayer } from "./player"

const BARS = 132

/** The loudness of a recording as a fixed number of bars between 0 and 1. */
export function barsOf(peaks: readonly number[], most: number): number[] {
  if (peaks.length === 0 || most <= 0) return Array.from({ length: BARS }, () => 0)
  return Array.from({ length: BARS }, (_, i) => {
    const at = Math.min(peaks.length - 1, Math.floor((i * peaks.length) / BARS))
    const peak = peaks[at] ?? 0
    return Number.isFinite(peak) ? Math.min(1, Math.max(0, peak / most)) : 0
  })
}

type Lane = "one" | "them" | "you"

function lanePath(bars: readonly number[], from: number, to: number, lane: Lane): string {
  let d = ""
  for (let i = from; i < to; i++) {
    const x = i * 3
    const h = Math.max(1.5, (bars[i] ?? 0) * (lane === "one" ? 34 : 18))
    if (lane === "one") d += `M${x} ${20 - h / 2}h1.7v${h}h-1.7z`
    else if (lane === "them") d += `M${x} ${19.5 - h}h1.7v${h}h-1.7z`
    else d += `M${x} 20.5h1.7v${h}h-1.7z`
  }
  return d
}

const sideLabel = (side: CallSide) => t(side === "both" ? "callsp.record.both" : `callsp.transcript.${side}`)

export function Recording({ label, media, player }: { label: string; media: CallMedia; player: OnePlayer }) {
  const { them, you, peaks, sides, seconds } = media
  const lanes = useMemo<{ lane: Lane; bars: number[] }[]>(() => {
    if (them?.length && you?.length) {
      const most = Math.max(...them, ...you)
      return [
        { lane: "them", bars: barsOf(them, most) },
        { lane: "you", bars: barsOf(you, most) },
      ]
    }
    return [{ lane: "one", bars: barsOf(peaks, Math.max(0, ...peaks)) }]
  }, [them, you, peaks])
  const head = seconds > 0 ? Math.min(BARS, Math.round((player.position / seconds) * BARS)) : 0
  return (
    <div role="group" aria-label={label} className="grid min-w-0 gap-1">
      <div className="flex min-w-0 items-center gap-3">
        <IconButton
          variant="ghost"
          label={player.playing ? kitProps.voicemailPlayer.pauseLabel : kitProps.voicemailPlayer.playLabel}
          loading={player.loading}
          onClick={player.toggle}
          className="corner-round size-9 rounded-full bg-selected max-md:size-11"
        >
          {!player.loading && (player.playing ? <Pause aria-hidden /> : <Play aria-hidden className="ms-px" />)}
        </IconButton>
        <span className="relative block h-9 min-w-0 flex-1 rounded-md focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-ring max-md:h-11">
          <svg
            aria-hidden
            viewBox={`0 0 ${BARS * 3} 40`}
            preserveAspectRatio="none"
            className="absolute inset-0 size-full rtl:-scale-x-100"
          >
            {lanes.map(({ lane, bars }) => (
              <g
                key={lane}
                className={cn(
                  "transition-opacity duration-150",
                  lane === "you" ? "fill-primary" : "fill-foreground",
                  lane !== "one" && player.side !== "both" && player.side !== lane && "opacity-20",
                )}
              >
                <path d={lanePath(bars, 0, head, lane)} />
                <path d={lanePath(bars, head, BARS, lane)} className="opacity-40" />
              </g>
            ))}
          </svg>
          <input
            type="range"
            aria-label={t("callsp.record.position", { label })}
            aria-valuetext={t("callsp.record.positionText", {
              position: span(player.position),
              duration: span(seconds),
            })}
            min={0}
            max={Math.max(1, Math.floor(seconds))}
            step={1}
            value={Math.floor(player.position)}
            onChange={(e) => player.seek(Number(e.target.value))}
            className="absolute inset-0 size-full cursor-pointer opacity-0"
          />
        </span>
        <span aria-hidden className="w-9 shrink-0 text-end text-xs text-muted-foreground tabular-nums">
          {span(player.started ? player.position : seconds)}
        </span>
      </div>
      {sides === 2 && player.started && (
        <div
          role="group"
          aria-label={t("callsp.history.side.label")}
          className="ms-10 flex flex-wrap items-center max-md:ms-11"
        >
          {callSides.map((side) => (
            <Button
              key={side}
              variant="quiet"
              size="sm"
              aria-pressed={player.side === side}
              className="text-xs aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-foreground max-md:min-h-11"
              onClick={() => player.onSide(side)}
            >
              {sideLabel(side)}
            </Button>
          ))}
        </div>
      )}
    </div>
  )
}

function Spoken({
  part,
  name,
  same,
  active,
  onPlay,
}: {
  part: TranscriptPart
  name: string
  same: boolean
  active: boolean
  onPlay: () => void
}) {
  const who = part.side === "you" ? kitProps.talkTimeline.labels.you : part.side === "them" ? name : ""
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-x-4 sm:grid-cols-[6.25rem_minmax(0,1fr)]">
      <span className="flex min-w-0 items-baseline gap-2 sm:block">
        {who && (
          <span
            dir="auto"
            className={cn(
              "block truncate text-xs font-medium",
              part.side === "you" && "text-primary",
              same && "sr-only",
            )}
          >
            {who}
          </span>
        )}
        <button
          type="button"
          onClick={onPlay}
          aria-label={t("callsp.record.playFrom", { time: span(part.from) })}
          className="-mx-1 rounded-sm px-1 text-2xs text-muted-foreground tabular-nums hover:text-foreground max-md:min-h-11 max-md:px-2"
        >
          {span(part.from)}
        </button>
      </span>
      <p
        dir="auto"
        className={cn(
          "min-w-0 text-sm leading-normal [overflow-wrap:anywhere]",
          part.missing && "text-muted-foreground italic",
          active && "underline decoration-primary/60 decoration-2 underline-offset-4",
        )}
      >
        {part.missing ? t("callsp.transcript.missing") : part.text}
      </p>
    </li>
  )
}

function WholeText({ call, name, player }: { call: string; name: string; player: OnePlayer }) {
  const q = useQuery(`calls:transcript:${call}`, () => callsTranscript({ id: call }))
  if (q.error && !q.data)
    return (
      <p role="alert" className="text-xs text-danger">
        {errorText(q.error)}
      </p>
    )
  if (!q.data) return <Quiet>{t("app.loading")}</Quiet>
  const { parts } = q.data
  const current = player.playing ? parts.findLast((p) => p.from <= player.position) : undefined
  return (
    <ol className="grid min-w-0 gap-2.5">
      {parts.map((part, i) => (
        <Spoken
          key={`${part.side} ${part.from}`}
          part={part}
          name={name}
          same={parts[i - 1]?.side === part.side}
          active={part === current}
          onPlay={() => player.playFrom(part.from)}
        />
      ))}
    </ol>
  )
}

/** What was said in a recording: the beginning, the whole text on a press, or why there is none. */
export function Transcript({
  call,
  brief,
  name,
  sides,
  allowed,
  player,
  onAsk,
}: {
  call: string
  brief: TranscriptBrief
  name: string
  sides: number
  allowed: boolean
  player: OnePlayer
  onAsk: () => void
}) {
  const [open, setOpen] = useState(false)
  const { state } = brief
  const why = brief.problem ? t(`callsp.transcript.problem.${brief.problem}`) : undefined
  const again = allowed && (
    <TextButton className="max-md:min-h-11" onClick={onAsk}>
      {t("callsp.transcript.retry")}
    </TextButton>
  )
  if (state === "silent") return <Quiet>{t("callsp.transcript.silent")}</Quiet>
  if (state === "writing" || state === "waiting")
    return (
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 text-xs text-muted-foreground">
        <span
          aria-hidden
          className={cn(
            "size-1.5 shrink-0 translate-y-[-1px] rounded-full",
            state === "writing" ? "animate-live-pulse bg-agent" : "inset-ring inset-ring-muted-foreground",
          )}
        />
        <p role="status" className="min-w-0 flex-1">
          {t(`callsp.transcript.${state}`)}
          {why && `. ${why}`}
        </p>
        {state === "waiting" && why && again}
      </div>
    )
  if (state === "failed")
    return (
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <p className="min-w-0 text-muted-foreground">
          <span className="font-medium text-warn">{t("callsp.transcript.failed")}.</span> {why}
        </p>
        {again}
      </div>
    )
  const more = brief.more || sides === 2
  return (
    <div role="group" aria-label={t("callsp.transcript.label")} className="grid min-w-0 gap-2">
      {open ? (
        <WholeText call={call} name={name} player={player} />
      ) : (
        <p dir="auto" className="text-base leading-normal [overflow-wrap:anywhere]">
          {brief.excerpt}
        </p>
      )}
      {more && (
        <TextButton
          aria-expanded={open}
          className="justify-self-start text-xs max-md:-my-2 max-md:min-h-11"
          onClick={() => setOpen(!open)}
        >
          {open ? t("callsp.transcript.hide") : t("callsp.transcript.whole")}
        </TextButton>
      )}
      <Quiet>{t("callsp.transcript.byModel")}</Quiet>
    </div>
  )
}
