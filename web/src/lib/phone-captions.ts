import { useEffect, useState } from "react"
import { ApiError, wsUrl } from "../api/request"

export const CAPTIONS_PATH = "/api/v1/device/captions"
export const MAX_LINES = 200
const MAX_TEXT = 2000
const MAX_APP = 100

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
  problem?: CaptionsProblem
}

/** Captions of what the phone plays, while on. The history stays in this tab only. */
export function usePhoneCaptions(on: boolean): PhoneCaptions {
  const [state, setState] = useState<PhoneCaptions>({ status: "closed", lines: [], hearing: false })
  useEffect(() => {
    if (!on) return () => undefined
    let stopped = false
    let attempt = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    let sock: WebSocket | undefined
    let n = 0
    const open = () => {
      let ready = false
      let final = false
      setState((s) => ({ ...s, status: "connecting" }))
      const ws = new WebSocket(wsUrl(CAPTIONS_PATH))
      sock = ws
      ws.addEventListener("message", (ev: MessageEvent<unknown>) => {
        const m = parseCaptions(ev.data, ready)
        if (!m) return
        switch (m.type) {
          case "ready":
            ready = true
            attempt = 0
            setState((s) => ({ ...s, status: "live", problem: undefined }))
            return
          case "speech":
            setState((s) => ({ ...s, hearing: true }))
            return
          case "caption":
            setState((s) => ({
              ...s,
              hearing: false,
              problem: undefined,
              lines: addCaption(s.lines, m.text, Date.now(), `c${++n}`, m.app),
            }))
            return
          case "problem":
            final = m.ends
            setState((s) => ({ ...s, hearing: false, problem: m.problem }))
        }
      })
      ws.addEventListener("close", () => {
        if (sock === ws) sock = undefined
        if (stopped) return
        setState((s) => ({ ...s, status: "closed", hearing: false }))
        if (final) return
        timer = setTimeout(open, reconnectIn(attempt++))
      })
    }
    open()
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
      sock?.close()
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
