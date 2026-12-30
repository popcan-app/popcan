import { useEffect, useState } from "react"
import { ApiError, wsUrl } from "../api/request"
import { audioAvailable, readDeviceAudio } from "./device-audio"
import { thisDevice, thisHearing } from "./hearing/browser"
import { runs } from "./hearing/busy"
import { CAPTION_CUT } from "./hearing/cut"
import { toRate } from "./hearing/sound"
import type { Heard, HearingError } from "./hearing/types"

export const CAPTIONS_PATH = "/api/v1/device/captions"
export const MAX_LINES = 200
const MAX_TEXT = 2000
const MAX_APP = 100
const KNOWN_MS = 1000

export type CaptionsProblem = "off" | "unsupported" | "busy" | "failed" | "unset" | "cloud" | "slow"
export type CaptionsStatus = "connecting" | "live" | "closed"

export interface Caption {
  id: string
  text: string
  at: number
  /** The app on the phone's screen when it was heard. */
  app?: string
}

export type CaptionsEvent =
  | { type: "ready" }
  | { type: "speech" }
  | { type: "caption"; text: string; app?: string }
  | { type: "problem"; problem: CaptionsProblem; ends: boolean }

const ENDS = new Set(["off", "unsupported", "busy", "failed", "ended"])

/** Reads one message of the captions socket. Before ready, an error ends the stream; after it, an error is about one phrase. */
export function parseCaptions(raw: unknown, ready: boolean): CaptionsEvent | null {
  if (typeof raw !== "string") return null
  let v: unknown
  try {
    v = JSON.parse(raw)
  } catch {
    return null
  }
  if (typeof v !== "object" || v === null || Array.isArray(v)) return null
  const o = v as Record<string, unknown>
  switch (o.type) {
    case "ready":
      return { type: "ready" }
    case "speech":
      return { type: "speech" }
    case "transcript":
      if (typeof o.text !== "string" || o.text.trim() === "") return null
      return typeof o.app === "string" && o.app.trim() !== ""
        ? { type: "caption", text: o.text.trim().slice(0, MAX_TEXT), app: o.app.trim().slice(0, MAX_APP) }
        : { type: "caption", text: o.text.trim().slice(0, MAX_TEXT) }
    case "error": {
      const code = typeof o.code === "string" ? o.code : "failed"
      if (!ready && ENDS.has(code)) {
        const problem = code === "ended" ? "failed" : (code as CaptionsProblem)
        return {
          type: "problem",
          problem,
          ends: code === "off" || code === "unsupported",
        }
      }
      if (code === "unset" || code === "cloud") return { type: "problem", problem: code, ends: false }
      return {
        type: "problem",
        problem: code === "busy" ? "slow" : "failed",
        ends: false,
      }
    }
  }
  return null
}

/** Adds a caption at the end and keeps the newest MAX_LINES. */
export function addCaption(lines: readonly Caption[], text: string, at: number, id: string, app?: string): Caption[] {
  const next = [...lines, app ? { id, text, at, app } : { id, text, at }]
  return next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next
}

export function reconnectIn(attempt: number): number {
  return Math.min(1000 * 2 ** attempt, 30_000)
}

export interface PhoneCaptions {
  status: CaptionsStatus
  lines: Caption[]
  hearing: boolean
  /** What is being said now, while this device writes the captions. */
  words?: string
  problem?: CaptionsProblem
}

type Change = (f: (s: PhoneCaptions) => PhoneCaptions) => void

let count = 0

const withLine = (s: PhoneCaptions, text: string, app?: string): PhoneCaptions => ({
  ...s,
  hearing: false,
  words: undefined,
  problem: undefined,
  lines: addCaption(s.lines, text, Date.now(), `c${++count}`, app),
})

/** Runs one connection after another until it is stopped or one says that it was the last. */
function keepOpen(
  set: Change,
  connect: (closed: (final: boolean) => void, live: () => void) => () => void,
): () => void {
  let stopped = false
  let attempt = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let end: (() => void) | undefined
  const open = () => {
    set((s) => ({ ...s, status: "connecting" }))
    end = connect(
      (final) => {
        end = undefined
        if (stopped) return
        set((s) => ({ ...s, status: "closed", hearing: false, words: undefined }))
        if (!final) timer = setTimeout(open, reconnectIn(attempt++))
      },
      () => {
        attempt = 0
        set((s) => ({ ...s, status: "live", problem: undefined }))
      },
    )
  }
  open()
  return () => {
    stopped = true
    if (timer) clearTimeout(timer)
    end?.()
  }
}

/** The server listens to the phone and sends the captions. */
function fromServer(set: Change): () => void {
  return keepOpen(set, (closed, live) => {
    let ready = false
    let final = false
    const ws = new WebSocket(wsUrl(CAPTIONS_PATH))
    ws.addEventListener("message", (ev: MessageEvent<unknown>) => {
      const m = parseCaptions(ev.data, ready)
      switch (m?.type) {
        case "ready":
          ready = true
          live()
          return
        case "speech":
          set((s) => ({ ...s, hearing: true }))
          return
        case "caption":
          set((s) => withLine(s, m.text, m.app))
          return
        case "problem":
          final = m.ends
          set((s) => ({ ...s, hearing: false, problem: m.problem }))
      }
    })
    ws.addEventListener("close", () => closed(final))
    return () => ws.close()
  })
}

const PROBLEMS: Partial<Record<HearingError, CaptionsProblem>> = {
  unset: "unset",
  cloud: "cloud",
  consent: "off",
  busy: "slow",
  timeout: "slow",
}

/** This browser gets the phone's sound and writes the captions; what it cannot finish goes to the server. */
function fromHere(set: Change): () => void {
  const ear = thisHearing().open({
    use: "phone",
    live: true,
    cut: CAPTION_CUT,
    on: (e: Heard) => {
      if (e.type === "speech") set((s) => ({ ...s, hearing: true }))
      else if (e.type === "words") set((s) => ({ ...s, words: e.text }))
      else if (e.type === "phrase")
        set((s) => (e.text ? withLine(s, e.text) : { ...s, hearing: false, words: undefined }))
      else if (e.type === "failed")
        set((s) => ({ ...s, hearing: false, words: undefined, problem: PROBLEMS[e.code] ?? "failed" }))
    },
  })
  const stop = keepOpen(set, (closed, live) => {
    return readDeviceAudio({
      begins: live,
      samples: toRate((pcm) => ear.push(pcm)),
      end: (why) => {
        ear.end()
        if (why === "unsupported") set((s) => ({ ...s, problem: "unsupported" }))
        closed(why === "unsupported")
      },
    })
  })
  return () => {
    stop()
    ear.close()
  }
}

function start(set: Change): () => void {
  const device = thisDevice()
  let end: (() => void) | undefined
  let stopped = false
  void Promise.race([device.known(), new Promise((resolve) => setTimeout(resolve, KNOWN_MS))]).then(() => {
    if (stopped) return
    if (device.choice("phone").place === "device" && audioAvailable()) {
      end = fromHere(set)
      return
    }
    if (device.allows("phone")) device.opened()
    end = fromServer(set)
  })
  return () => {
    stopped = true
    end?.()
  }
}

/** Captions of what the phone plays, while on. The history stays in this tab only. */
export function usePhoneCaptions(on: boolean): PhoneCaptions {
  const [state, setState] = useState<PhoneCaptions>({ status: "closed", lines: [], hearing: false })
  useEffect(() => {
    if (!on) return () => undefined
    const release = runs("captions")
    const stop = start(setState)
    return () => {
      release()
      stop()
    }
  }, [on])
  return on ? state : { lines: state.lines, status: "closed", hearing: false }
}

export type SayProblem = "unset" | "cloud" | "busy" | "failed"

/** Why saying typed text failed, from the server's coded error. */
export function sayProblem(e: unknown): SayProblem {
  if (e instanceof ApiError && typeof e.body === "object" && e.body !== null) {
    const code = (e.body as { code?: unknown }).code
    if (code === "unset" || code === "cloud" || code === "busy") return code
  }
  return "failed"
}
