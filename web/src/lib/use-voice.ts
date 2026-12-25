import type { VoiceState } from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import { settingsPut } from "../api/api.gen"
import { wsUrl } from "../api/request"
import { t } from "../i18n"
import { useShellStatus } from "../shell/status"
import { isShortcut, parseShortcut } from "./a11y-keys"
import { announce } from "./announcer"
import { Chunker, level, LISTEN_RATE, Resampler, toPCM16 } from "./pcm"
import { noiseSuppression, voiceKeys, voiceMode, type VoiceMode } from "./prefs"
import { captureBlock, capturePage } from "./secure-context"
import { captureAvailable, startCapture, type CaptureEnd } from "./voice-capture"
import { LISTEN_PATH, parseVoiceMessage, type VoiceError } from "./voice-socket"
import { stopSpeaking, watchSpeaking } from "./voice-speak"

const CHUNK = LISTEN_RATE / 10
const KEEP_MIC_MS = 10_000

export type VoiceProblem = VoiceError | CaptureEnd | "closed"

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
  const r = useRef({
    o,
    mode,
    suppress: noiseSuppression(prefs),
    sock: null as WebSocket | null,
    mic: null as (() => void) | null,
    idle: undefined as ReturnType<typeof setTimeout> | undefined,
    listening: false,
    held: false,
  })
  useEffect(() => {
    r.current.o = o
    r.current.mode = mode
    r.current.suppress = noiseSuppression(prefs)
  })
  useEffect(() => watchSpeaking(setSpeakingNow), [])

  const fail = (p: VoiceProblem) => {
    r.current.listening = false
    const text = problemText(p)
    setError(text)
    setPhase("error")
    announce(text, "assertive")
  }

  const closeMic = () => {
    const c = r.current
    if (c.idle) clearTimeout(c.idle)
    c.idle = undefined
    c.mic?.()
    c.mic = null
    setLoudness(0)
  }

  const openSocket = (): WebSocket => {
    const c = r.current
    if (c.sock && (c.sock.readyState === WebSocket.OPEN || c.sock.readyState === WebSocket.CONNECTING)) return c.sock
    const s = new WebSocket(wsUrl(LISTEN_PATH))
    s.binaryType = "arraybuffer"
    c.sock = s
    s.addEventListener("message", (ev: MessageEvent<unknown>) => {
      if (typeof ev.data !== "string") return
      const m = parseVoiceMessage(ev.data)
      if (!m) return
      switch (m.type) {
        case "speech":
          stopSpeaking()
          c.o.onSpeech?.()
          return
        case "heard":
          if (c.mode === "pushToTalk") setPhase("thinking")
          return
        case "transcript":
          setTranscript(m.text)
          setPhase(c.listening ? "listening" : "idle")
          c.o.onPhrase(m.text)
          return
        case "nothing":
          setPhase(c.listening ? "listening" : "idle")
          if (c.mode === "pushToTalk") announce(t("a11y.voice.nothing"))
          return
        case "error":
          if (m.code === "busy") announce(problemText("busy"))
          else fail(m.code)
      }
    })
    s.addEventListener("close", () => {
      if (c.sock !== s) return
      c.sock = null
      if (c.listening) fail("closed")
    })
    return s
  }

  const send = (msg: Record<string, string>) => {
    const s = openSocket()
    const go = () => s.send(JSON.stringify(msg))
    if (s.readyState === WebSocket.OPEN) go()
    else s.addEventListener("open", go, { once: true })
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
          if (c.sock?.readyState === WebSocket.OPEN) c.sock.send(toPCM16(chunk))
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
    openSocket()
    openMic()
    send({ type: "start", mode: r.current.mode })
  }

  const end = () => {
    const c = r.current
    if (!c.listening) return
    c.listening = false
    send({ type: "end" })
    setPhase(c.mode === "pushToTalk" ? "thinking" : "idle")
    setLoudness(0)
    c.idle = setTimeout(closeMic, KEEP_MIC_MS)
  }

  // A closed socket hands out nothing more, also not what was still being recognised.
  const hangUp = () => {
    const c = r.current
    const s = c.sock
    c.sock = null
    s?.close()
  }

  const moved = useEffectEvent(() => {
    const c = r.current
    if (!c.sock) return
    const goesOn = c.listening && c.mode === "conversation"
    hangUp()
    if (goesOn) {
      send({ type: "start", mode: c.mode })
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
    if (c.sock?.readyState === WebSocket.OPEN) c.sock.send(JSON.stringify({ type: "cancel" }))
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
      c.sock?.close()
      c.sock = null
    }
  }, [])

  const setMode = (m: VoiceMode) => {
    if (r.current.listening) stop()
    setLocal({ mode: m, over: stored })
    void settingsPut({ key: "voice.mode" }, { value: m }).then(shell.reload)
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
  }
}
