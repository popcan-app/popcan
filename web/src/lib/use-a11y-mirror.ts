import type { MirrorAction, MirrorActArgs, MirrorNode } from "@popcan/ui"
import { useCallback, useEffect, useRef, useState } from "react"
import { wsUrl } from "../api/request"
import { t } from "../i18n"
import {
  a11yPath,
  failureOf,
  followsDeviceFocus,
  initialMirror,
  parseMessage,
  reduceMirror,
  windowChange,
  type AppGesture,
  type FailureCode,
  type GlobalAction,
  type MirrorState,
  type UserFocus,
} from "./a11y-mirror"
import { announce } from "./announcer"

const PRESENCE_MS = 30_000

export interface A11yMirror extends MirrorState {
  display: number
  failure?: FailureCode
  recognizing: boolean
  act: (node: MirrorNode, action: MirrorAction, args?: MirrorActArgs) => void
  /** Both answer whether the socket was open to take it. */
  global: (action: GlobalAction) => boolean
  gesture: (g: AppGesture) => boolean
  /** Asks the server's vision model what is on a screen with no elements. */
  recognize: () => void
}

function synthetic(s: MirrorState): number {
  let n = 0
  const walk = (ns: readonly MirrorNode[]) => {
    for (const x of ns) {
      if (x.origin === "synthetic") n++
      if (x.children) walk(x.children)
    }
  }
  for (const w of s.windows) walk(w.nodes)
  return n
}

const password = (count: number) => t("a11y.mirror.password", { count })

function focused(): boolean {
  return document.visibilityState === "visible" && document.hasFocus()
}

/** The phone's screen as the server's accessibility socket streams it, for the kit's DeviceA11yMirror. */
export function useA11yMirror(display: number, enabled: boolean): A11yMirror {
  const [state, setState] = useState<MirrorState>(initialMirror)
  const last = useRef<MirrorState>(initialMirror)
  const [failure, setFailure] = useState<FailureCode>()
  const ws = useRef<WebSocket | null>(null)
  const seq = useRef(0)
  const recognizeSeq = useRef(0)
  const userFocus = useRef<UserFocus>(undefined)
  const quiet = useRef(new Set<number>())
  const [recognizing, setRecognizing] = useState(false)
  const url = enabled ? a11yPath(display) : ""
  useEffect(() => {
    if (!url) return () => undefined
    let stopped = false
    let attempt = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    let beat: ReturnType<typeof setInterval> | undefined
    const presence = () => {
      const s = ws.current
      if (s?.readyState === WebSocket.OPEN) s.send(JSON.stringify({ type: "presence", focused: focused() }))
    }
    const open = () => {
      const sock = new WebSocket(wsUrl(url))
      ws.current = sock
      last.current = initialMirror
      setState(initialMirror)
      sock.addEventListener("open", presence)
      sock.addEventListener("message", (ev: MessageEvent<unknown>) => {
        if (typeof ev.data !== "string") return
        const m = parseMessage(ev.data)
        if (!m) return
        attempt = 0
        if ((m.type === "done" || m.type === "error") && m.seq !== undefined && quiet.current.delete(m.seq)) return
        if (m.type === "focus" && !followsDeviceFocus(m.id, userFocus.current, Date.now())) return
        switch (m.type) {
          case "announce":
            announce(m.text, m.politeness)
            return
          case "error":
            if (m.seq !== undefined && m.seq === recognizeSeq.current) {
              recognizeSeq.current = 0
              setRecognizing(false)
            }
            if (m.seq !== undefined || m.code === "busy") {
              const f = failureOf(m.code)
              setFailure(f)
              announce(t(`a11y.mirror.error.${f}`), "assertive")
            }
            return
          case "done":
            setFailure(undefined)
            if (m.seq === recognizeSeq.current) {
              recognizeSeq.current = 0
              setRecognizing(false)
              setTimeout(() => announce(t("a11y.mirror.recognized", { count: synthetic(last.current) })), 600)
            }
            return
        }
        const before = last.current
        const next = reduceMirror(before, m, password)
        const moved = before.status === "live" ? windowChange(before.windows, next.windows) : undefined
        if (moved) {
          announce(
            moved.app && moved.title && moved.app !== moved.title
              ? t("a11y.mirror.window", { app: moved.app, title: moved.title })
              : moved.app || moved.title,
          )
        }
        last.current = next
        setState(next)
      })
      sock.addEventListener("close", () => {
        if (ws.current === sock) ws.current = null
        if (stopped) return
        last.current = { ...last.current, status: "closed" }
        setState(last.current)
        attempt++
        timer = setTimeout(open, Math.min(500 * 2 ** attempt, 15_000))
      })
    }
    open()
    beat = setInterval(presence, PRESENCE_MS)
    window.addEventListener("focus", presence)
    window.addEventListener("blur", presence)
    document.addEventListener("visibilitychange", presence)
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
      if (beat) clearInterval(beat)
      window.removeEventListener("focus", presence)
      window.removeEventListener("blur", presence)
      document.removeEventListener("visibilitychange", presence)
      ws.current?.close()
      ws.current = null
    }
  }, [url])
  const send = useCallback((msg: Record<string, unknown>) => {
    const s = ws.current
    if (s?.readyState !== WebSocket.OPEN) return undefined
    seq.current++
    s.send(JSON.stringify({ ...msg, seq: seq.current }))
    return seq.current
  }, [])
  const act = useCallback(
    (node: MirrorNode, action: MirrorAction, args?: MirrorActArgs) => {
      const n = send({ type: "act", id: node.id, role: node.role, name: node.name ?? "", action, ...args })
      if (action !== "focus" || n === undefined) return
      userFocus.current = { id: node.id, at: Date.now() }
      quiet.current.add(n)
      if (quiet.current.size > 64) quiet.current.delete(quiet.current.values().next().value ?? 0)
    },
    [send],
  )
  const global = useCallback((action: GlobalAction) => send({ type: "global", action }) !== undefined, [send])
  const gesture = useCallback((g: AppGesture) => send({ type: "gesture", gesture: g }) !== undefined, [send])
  const recognize = useCallback(() => {
    const n = send({ type: "recognize" })
    if (n === undefined) return
    recognizeSeq.current = n
    setRecognizing(true)
    announce(t("a11y.mirror.recognizing"))
  }, [send])
  return {
    ...(url ? state : { ...initialMirror, status: "off" }),
    display,
    failure,
    recognizing,
    act,
    global,
    gesture,
    recognize,
  }
}
