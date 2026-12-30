import type { VoiceState } from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import { settingsPut } from "../api/api.gen"
import { t } from "../i18n"
import { useShellStatus } from "../shell/status"
import { isShortcut, parseShortcut } from "./a11y-keys"
import { announce } from "./announcer"
import { thisHearing } from "./hearing/browser"
import { KEEP_MS } from "./hearing/ledger"
import type { Ear, Heard, HearingError } from "./hearing/types"
import { Chunker, level, LISTEN_RATE, Resampler, toPCM16 } from "./pcm"
import { endOfSpeech, noiseSuppression, voiceKeys, voiceMode, type VoiceMode } from "./prefs"
import { captureBlock, capturePage } from "./secure-context"
import { captureAvailable, startCapture, type CaptureEnd } from "./voice-capture"
import { stopSpeaking, watchSpeaking } from "./voice-speak"

const CHUNK = LISTEN_RATE / 10
const KEEP_MIC_MS = 10_000

export type VoiceProblem = HearingError | CaptureEnd

export interface Voice {
  state: VoiceState
  mode: VoiceMode
  transcript?: string
  error?: string
  level: number
  available: boolean
  /** Why the microphone cannot be used on this page, when it cannot. */
  blocked?: "insecure" | "unsupported"
  shortcut: string
  setMode: (m: VoiceMode) => void
  start: () => void
  end: () => void
  stop: () => void
  /** Has what could not be written down tried once more, while its sound is still here. */
  again?: () => void
}

export interface VoiceOptions {
  /** A phrase as the speech model wrote it down. */
  onPhrase: (text: string) => void
  /** The owner started to speak: whatever the panel reads aloud stops before this is called. */
  onSpeech?: () => void
  /** Whether the shortcuts for talking and stopping work here. */
  keys?: boolean
  /** The stop shortcut was pressed: what the page runs for voice stops too. */
  onStopKey?: () => void
  /** What the phrases are for. After it changed, nothing said before is acted on. */
  place?: string
}

export function problemText(p: VoiceProblem): string {
  switch (p) {
    case "unset":
      return t("a11y.voice.error.unset")
    case "cloud":
      return t("a11y.voice.error.cloud")
    case "consent":
    case "refused":
      return t("a11y.voice.error.refused")
    case "timeout":
      return t("a11y.voice.error.timeout")
    case "busy":
      return t("a11y.voice.error.busy")
    case "denied":
      return t("a11y.voice.error.denied")
    case "unsupported":
      return t("a11y.voice.error.unsupported")
    case "insecure":
      return t("a11y.voice.error.insecure")
  }
  return t("a11y.voice.error.failed")
}

/** The panel's microphone: push to talk sends what was said between start and end, conversation finds the phrases. */
export function useVoice(o: VoiceOptions): Voice {
  const shell = useShellStatus()
  const prefs = shell.data?.prefs
  const stored = voiceMode(prefs)
  const [local, setLocal] = useState<{ mode: VoiceMode; over: VoiceMode }>()
  const mode = local && local.over === stored ? local.mode : stored
  const [phase, setPhase] = useState<"idle" | "listening" | "thinking" | "error">("idle")
  const [speakingNow, setSpeakingNow] = useState(false)
  const [transcript, setTranscript] = useState<string>()
  const [error, setError] = useState<string>()
  const [loudness, setLoudness] = useState(0)
  const [kept, setKept] = useState(false)
  const r = useRef({
    o,
    mode,
    suppress: noiseSuppression(prefs),
    endMs: endOfSpeech(prefs),
    ear: null as Ear | null,
    /** What the ear was opened for. */
    kind: "",
    waiting: 0,
    forget: undefined as ReturnType<typeof setTimeout> | undefined,
    mic: null as (() => void) | null,
    idle: undefined as ReturnType<typeof setTimeout> | undefined,
    listening: false,
    said: false,
    held: false,
  })
  useEffect(() => {
    r.current.o = o
    r.current.mode = mode
    r.current.suppress = noiseSuppression(prefs)
    r.current.endMs = endOfSpeech(prefs)
  })
  useEffect(() => watchSpeaking(setSpeakingNow), [])

  const closeMic = () => {
    const c = r.current
    if (c.idle) clearTimeout(c.idle)
    c.idle = undefined
    c.mic?.()
    c.mic = null
    setLoudness(0)
  }

  const fail = (p: VoiceProblem) => {
    const c = r.current
    c.listening = false
    if (c.mic) c.idle ??= setTimeout(closeMic, KEEP_MIC_MS)
    const text = problemText(p)
    setError(text)
    setPhase("error")
    announce(text, "assertive")
  }

  const letGo = () => {
    const c = r.current
    if (c.forget) clearTimeout(c.forget)
    c.forget = undefined
    setKept(false)
  }

  const heard = (e: Heard) => {
    const c = r.current
    switch (e.type) {
      case "speech":
        stopSpeaking()
        c.o.onSpeech?.()
        return
      case "words":
        setTranscript(e.text)
        return
      case "phrase":
        c.waiting = Math.max(0, c.waiting - 1)
        setPhase(c.listening ? "listening" : c.waiting > 0 ? "thinking" : "idle")
        if (e.text) {
          setTranscript(e.text)
          c.o.onPhrase(e.text)
        } else if (c.mode === "pushToTalk") announce(t("a11y.voice.nothing"))
        return
      case "failed":
        c.waiting = Math.max(0, c.waiting - 1)
        if (e.code === "busy" || (c.listening && c.mode === "pushToTalk")) announce(problemText(e.code), "assertive")
        else {
          if (c.listening) c.ear?.end()
          fail(e.code)
        }
        letGo()
        setKept(true)
        c.forget = setTimeout(letGo, KEEP_MS)
    }
  }

  const closeEar = () => {
    const c = r.current
    c.ear?.close()
    c.ear = null
    c.waiting = 0
    letGo()
  }

  const openEar = (): Ear => {
    const c = r.current
    const kind = `${c.mode} ${c.endMs}`
    if (c.kind !== kind) closeEar()
    c.kind = kind
    c.ear ??= thisHearing().open({
      use: "chat",
      live: true,
      cut: c.mode === "conversation" ? { endMs: c.endMs } : undefined,
      on: heard,
    })
    return c.ear
  }

  const openMic = () => {
    const c = r.current
    if (c.idle) clearTimeout(c.idle)
    c.idle = undefined
    if (c.mic) return
    let resampler: Resampler | undefined
    let rate = 0
    const chunker = new Chunker(CHUNK)
    c.mic = startCapture({
      noiseSuppression: c.suppress,
      onSamples: (samples, at) => {
        if (!resampler || rate !== at) {
          rate = at
          resampler = new Resampler(at, LISTEN_RATE)
        }
        for (const chunk of chunker.push(resampler.push(samples))) {
          if (!c.listening) continue
          setLoudness(level(chunk))
          c.said = true
          c.ear?.push(new Int16Array(toPCM16(chunk)))
        }
      },
      onEnd: (why) => {
        c.mic = null
        if (why !== "stopped") fail(why)
      },
    })
  }

  const start = () => {
    if (!captureAvailable()) {
      fail("unsupported")
      return
    }
    stopSpeaking()
    setError(undefined)
    setTranscript(undefined)
    r.current.listening = true
    setPhase("listening")
    r.current.said = false
    openEar()
    openMic()
  }

  const end = () => {
    const c = r.current
    if (!c.listening) return
    c.listening = false
    const said = c.mode === "pushToTalk" && c.said
    if (said) c.waiting++
    else if (c.mode === "pushToTalk") announce(t("a11y.voice.nothing"))
    setPhase(said ? "thinking" : "idle")
    setLoudness(0)
    c.ear?.end()
    c.idle ??= setTimeout(closeMic, KEEP_MIC_MS)
  }

  const moved = useEffectEvent(() => {
    const c = r.current
    if (!c.ear) return
    const goesOn = c.listening && c.mode === "conversation"
    closeEar()
    if (goesOn) {
      openEar()
      return
    }
    c.listening = false
    c.held = false
    closeMic()
    setTranscript(undefined)
    setPhase("idle")
  })
  const place = useRef(o.place)
  useEffect(() => {
    if (place.current === o.place) return
    place.current = o.place
    moved()
  }, [o.place])

  const stop = () => {
    const c = r.current
    c.listening = false
    stopSpeaking()
    c.ear?.cancel()
    c.waiting = 0
    letGo()
    closeMic()
    setPhase("idle")
  }

  useEffect(() => {
    const c = r.current
    return () => {
      c.listening = false
      if (c.idle) clearTimeout(c.idle)
      c.mic?.()
      c.mic = null
      if (c.forget) clearTimeout(c.forget)
      c.ear?.close()
      c.ear = null
    }
  }, [])

  const setMode = (m: VoiceMode) => {
    if (r.current.listening) stop()
    closeEar()
    setLocal({ mode: m, over: stored })
    void settingsPut({ key: "voice.mode" }, { value: m }).then(shell.reload)
  }

  const again = () => {
    letGo()
    setError(undefined)
    if (!r.current.ear?.again()) {
      setPhase("idle")
      return
    }
    r.current.waiting++
    setPhase("thinking")
  }

  const keys = voiceKeys(prefs)
  const handlers = useRef({ start, end, stop, keys, onStopKey: o.onStopKey })
  useEffect(() => {
    handlers.current = { start, end, stop, keys, onStopKey: o.onStopKey }
  })
  useEffect(() => {
    if (!o.keys) return () => undefined
    const c = r.current
    const down = (e: KeyboardEvent) => {
      const h = handlers.current
      if (isShortcut(e, h.keys.stop)) {
        e.preventDefault()
        h.stop()
        h.onStopKey?.()
        return
      }
      if (!isShortcut(e, h.keys.talk) || e.repeat) return
      e.preventDefault()
      if (c.mode === "pushToTalk") {
        c.held = true
        h.start()
      } else if (c.listening) h.stop()
      else h.start()
    }
    const up = (e: KeyboardEvent) => {
      const h = handlers.current
      if (!c.held || e.code !== parseShortcut(h.keys.talk)?.code) return
      c.held = false
      h.end()
    }
    window.addEventListener("keydown", down)
    window.addEventListener("keyup", up)
    return () => {
      window.removeEventListener("keydown", down)
      window.removeEventListener("keyup", up)
    }
  }, [o.keys])

  const state: VoiceState = phase === "idle" && speakingNow ? "speaking" : phase
  return {
    state,
    mode,
    transcript,
    error,
    level: loudness,
    available: captureAvailable(),
    blocked: captureBlock(capturePage()),
    shortcut: keys.talk,
    setMode,
    start,
    end,
    stop,
    again: kept ? again : undefined,
  }
}
