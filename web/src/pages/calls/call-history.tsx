import {
  CallList,
  Input,
  LineTag,
  SegmentedControl,
  SegmentedControlItem,
  VoicemailPlayer,
  type CallEntry,
} from "@popcan/ui"
import { Search } from "lucide-react"
import { useEffect, useEffectEvent, useRef, useState, useSyncExternalStore, type ReactNode } from "react"
import {
  callsCallBack,
  callsHeard,
  callsList,
  callsOverview,
  numbersOverview,
  type CallRecord,
  type NumbersLine,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { when } from "../../lib/format"
import { useDebounced } from "../../lib/use-debounced"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { usePhone } from "../../shell/phone"
import {
  audioPath,
  callable,
  calledByName,
  callDirection,
  callNote,
  callSides,
  dialRefusal,
  dialLine,
  unseenMissed,
  upsertItems,
  voiceLines,
  type CallNote,
  type CallSide,
} from "./calls-model"
import { CallTranscriptView } from "./call-transcript"
import { shortLabel } from "../numbers/numbers-model"

type ListFilter = "all" | "missed" | "blocked" | "agent" | "voicemail"

interface AudioState {
  id?: string
  side: CallSide
  playing: boolean
  loading: boolean
  position: number
}

const idle: AudioState = { side: "both", playing: false, loading: false, position: 0 }

class CallPlayer {
  private el: HTMLAudioElement | null = null
  private state: AudioState = idle
  private readonly subs = new Set<() => void>()

  subscribe = (f: () => void) => {
    this.subs.add(f)
    return () => {
      this.subs.delete(f)
    }
  }

  snapshot = () => this.state

  private set(next: Partial<AudioState>) {
    this.state = { ...this.state, ...next }
    for (const f of this.subs) f()
  }

  private audio(): HTMLAudioElement | null {
    if (this.el || typeof Audio === "undefined") return this.el
    const el = new Audio()
    el.preload = "none"
    el.addEventListener("timeupdate", () => this.set({ position: el.currentTime }))
    el.addEventListener("playing", () => this.set({ playing: true, loading: false }))
    el.addEventListener("pause", () => this.set({ playing: false, loading: false }))
    el.addEventListener("error", () => this.set({ playing: false, loading: false }))
    el.addEventListener("ended", () => this.set({ playing: false, loading: false, position: 0 }))
    this.el = el
    return el
  }

  /** Answers whether it plays: a pause that comes first is no failure. */
  play(id: string, side: CallSide): Promise<boolean> {
    const el = this.audio()
    if (!el) return Promise.reject(new Error("no audio"))
    if (this.state.id !== id || this.state.side !== side) {
      const from = this.state.id === id ? el.currentTime : 0
      el.src = audioPath(id, side)
      el.currentTime = from
      this.set({ id, side, playing: false, loading: true, position: from })
    } else this.set({ loading: true })
    return el.play().then(
      () => true,
      (e: unknown) => {
        this.set({ playing: false, loading: false })
        if (e instanceof DOMException && e.name === "AbortError") return false
        throw e
      },
    )
  }

  pause() {
    this.el?.pause()
  }

  stop() {
    this.el?.pause()
    this.el?.removeAttribute("src")
    this.state = idle
  }
}

function useCallAudio(onHeard: () => void) {
  const [player] = useState(() => new CallPlayer())
  const state = useSyncExternalStore(player.subscribe, player.snapshot)
  useEffect(() => () => player.stop(), [player])
  const toggle = (c: CallRecord, play: boolean, side: CallSide = state.id === c.id ? state.side : "both") => {
    if (!play) {
      player.pause()
      return
    }
    void attempt(async () => {
      if ((await player.play(c.id, side)) && c.media && !c.media.heard) callsHeard({ id: c.id }).then(onHeard, () => {})
    })
  }
  return { state, toggle }
}

function useCallPages(filter: ListFilter, peer: string | undefined, query: string) {
  const key = `calls:list:${filter}:${peer ?? ""}:${query}`
  const search = query || undefined
  const q = useQuery(key, () => callsList({ limit: 50, filter, peer, q: search }), 30_000)
  const [more, setMore] = useState<{ key: string; items: CallRecord[]; next?: string }>({ key: "", items: [] })
  const [loadingMore, setLoadingMore] = useState(false)
  const extra = more.key === key ? more : undefined
  const items = upsertItems(q.data?.items ?? [], extra?.items ?? [])
  const next = extra ? extra.next : q.data?.next
  const loadMore = () => {
    if (!next) return
    setLoadingMore(true)
    void attempt(async () => {
      const r = await callsList({ cursor: next, limit: 50, filter, peer, q: search })
      setMore({ key, items: [...(extra?.items ?? []), ...r.items], next: r.next })
    }).then(() => setLoadingMore(false))
  }
  const reload = () => {
    setMore({ key: "", items: [] })
    q.reload()
  }
  return { q, items, next, loadMore, loadingMore, reload }
}

export function noteText(n: CallNote | undefined): string | undefined {
  switch (n) {
    case "spam":
      return t("callsp.note.spam")
    case "blocked":
      return t("callsp.note.blocked")
    case "voicemail":
      return t("callsp.note.voicemail")
    case "recording":
      return t("callsp.note.recording")
    case "agent":
      return t("callsp.note.agent")
  }
  return undefined
}

export function peerName(c: Pick<CallRecord, "name" | "peer">): string {
  if (c.name?.trim()) return c.name
  return c.peer === "anonymous" ? t("callsp.anonymous") : c.peer
}

export function lineTagOf(lines: readonly NumbersLine[], id: string): ReactNode {
  const l = lines.find((x) => x.id === id)
  return l ? <LineTag accent={l.accent} label={shortLabel(l)} /> : undefined
}

export function CallHistory({
  label,
  filter = "all",
  peer,
  lines,
  voice,
  outgoing,
  callBack = false,
  searchable = false,
  toText = false,
  onSelect,
  showAvatars,
  noteVariant,
  emptyTitle,
  emptyDescription,
  onChanged,
}: {
  label: string
  filter?: ListFilter
  peer?: string
  lines: readonly NumbersLine[]
  voice: readonly string[]
  outgoing?: string
  callBack?: boolean
  searchable?: boolean
  toText?: boolean
  onSelect?: (c: CallRecord) => void
  showAvatars?: boolean
  noteVariant?: "line" | "box"
  emptyTitle: string
  emptyDescription?: string
  onChanged?: () => void
}) {
  const now = useNow(60_000)
  const { dial } = usePhone()
  const [text, setText] = useState("")
  const [query, setQuery] = useState("")
  const search = useDebounced(setQuery, 250)
  const pages = useCallPages(filter, peer, query)
  const audio = useCallAudio(() => {
    pages.reload()
    onChanged?.()
  })
  const { q, items } = pages
  const marked = useRef(new Set<string>())
  const markSeen = useEffectEvent((ids: string[]) => {
    const fresh = ids.filter((id) => !marked.current.has(id))
    if (fresh.length === 0 || document.visibilityState !== "visible") return
    for (const id of fresh) marked.current.add(id)
    void Promise.allSettled(fresh.map((id) => callsHeard({ id }))).then(() => onChanged?.())
  })
  const missed = unseenMissed(items).join(" ")
  useEffect(() => {
    if (missed) markSeen(missed.split(" "))
  }, [missed])
  const calls: CallEntry[] = items.map((c) => {
    const name = peerName(c)
    const refusal = dialRefusal(c)
    return {
      id: c.id,
      name,
      number: c.name?.trim() && c.peer !== "anonymous" ? c.peer : undefined,
      seed: c.peer,
      direction: callDirection(c),
      time: when(c.at, now),
      dateTime: new Date(c.at * 1000).toISOString(),
      durationSeconds: c.duration > 0 ? c.duration : undefined,
      line: lineTagOf(lines, c.line),
      note: refusal
        ? t(`callsp.dock.ended.${refusal}`)
        : c.media && c.notice === "failed"
          ? t("callsp.history.noticeFailed")
          : noteText(callNote(c)),
      voicemail: c.media ? (
        <div className="grid min-w-0 gap-1.5">
          <VoicemailPlayer
            {...kitProps.voicemailPlayer}
            label={
              c.media.kind === "voicemail"
                ? t("inbox.calls.history.voicemail", { name })
                : t("callsp.history.recording", { name })
            }
            durationSeconds={c.media.seconds}
            peaks={c.media.peaks}
            playing={audio.state.id === c.id && audio.state.playing}
            loading={audio.state.id === c.id && audio.state.loading}
            positionSeconds={audio.state.id === c.id ? audio.state.position : 0}
            onPlayingChange={(p) => audio.toggle(c, p)}
          />
          {c.media.sides === 2 && (
            <SegmentedControl
              aria-label={t("callsp.history.side.label")}
              value={audio.state.id === c.id ? audio.state.side : "both"}
              onValueChange={(v) =>
                audio.toggle(
                  c,
                  true,
                  callSides.find((s) => s === v),
                )
              }
            >
              {callSides.map((s) => (
                <SegmentedControlItem key={s} value={s}>
                  {t(`callsp.transcript.${s}`)}
                </SegmentedControlItem>
              ))}
            </SegmentedControl>
          )}
          {c.media.startMissed && (
            <p className="px-1 text-xs text-muted-foreground">{t("callsp.history.startMissed")}</p>
          )}
          <CallTranscriptView
            call={c.id}
            name={name}
            brief={c.transcript}
            query={query}
            allowed={toText}
            onChanged={pages.reload}
          />
        </div>
      ) : undefined,
    }
  })
  const callBackTo = (id: string) => {
    const c = items.find((x) => x.id === id)
    if (!c) return
    if (calledByName(c.peer)) {
      void attempt(async () => {
        const back = await callsCallBack({ id })
        await dial(back.line, back.to)
      })
      return
    }
    if (!callable(c.peer)) return
    const line = dialLine(voice, c.line, outgoing)
    if (line) void dial(line, c.peer)
  }
  const list = (
    <CallList
      {...kitProps.callList}
      label={label}
      calls={calls}
      showAvatars={showAvatars}
      noteVariant={noteVariant}
      onCallBack={callBack && voice.length > 0 ? callBackTo : undefined}
      onSelect={
        onSelect
          ? (id) => {
              const c = items.find((x) => x.id === id)
              if (c) onSelect(c)
            }
          : undefined
      }
      state={q.loading && !q.data ? "loading" : q.error && !q.data ? "error" : undefined}
      error={q.error ? q.error.message || t("callsp.error") : undefined}
      onRetry={pages.reload}
      emptyTitle={query ? t("callsp.search.empty") : emptyTitle}
      emptyDescription={query ? undefined : emptyDescription}
      hasMore={Boolean(pages.next)}
      onLoadMore={pages.loadMore}
      loadingMore={pages.loadingMore}
      loadMoreLabel={t("app.loadMore")}
    />
  )
  if (!searchable) return list
  return (
    <>
      <div className="flex min-w-0 border-b border-border px-3 py-1.5">
        <Input
          type="search"
          variant="search"
          aria-label={t("callsp.search.label")}
          placeholder={t("callsp.search.placeholder")}
          maxLength={100}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            search(e.target.value.trim())
          }}
          start={<Search />}
          className="flex-1"
        />
      </div>
      {list}
    </>
  )
}

export function useCallLines() {
  const ov = useQuery("calls:lines", () => numbersOverview(), 60_000)
  const calls = useQuery("calls:overview", () => callsOverview(), 30_000)
  return {
    lines: ov.data?.lines ?? noLines,
    voice: voiceLines(calls.data?.routes ?? []),
    missed: calls.data?.missed ?? 0,
    toText: calls.data?.toText ?? false,
    reload: () => {
      ov.reload()
      calls.reload()
    },
  }
}

const noLines: NumbersLine[] = []
