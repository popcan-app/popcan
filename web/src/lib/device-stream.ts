import { useEffect, useRef, useState } from "react"
import { wsUrl } from "../api/request"
import { runs } from "./hearing/busy"
import { useShown } from "./page-visible"
import { VideoPlayer, webCodecsAvailable, webCodecsDecoder } from "./video-player"

export const KEY_BACK = 4
export const KEY_HOME = 3
export const KEY_POWER = 26
export const KEY_RECENTS = 187
export const KEY_NOTIFICATIONS = 83

export type StreamInput =
  | { type: "tap"; x: number; y: number }
  | { type: "swipe"; x: number; y: number; x2: number; y2: number; ms: number }
  | { type: "key"; code: number; meta?: number }
  | { type: "text"; text: string }

export type StreamStatus = "connecting" | "live" | "unsupported" | "closed"

export interface Size {
  width: number
  height: number
}

export interface Box {
  left: number
  top: number
  width: number
  height: number
}

function clamp(v: number, size: number): number {
  return Math.min(Math.max(v, 0), size - 1)
}

export function toDevice(clientX: number, clientY: number, box: Box, size: Size): { x: number; y: number } | null {
  if (box.width <= 0 || box.height <= 0 || size.width <= 0 || size.height <= 0) return null
  const scale = Math.min(box.width / size.width, box.height / size.height)
  const w = size.width * scale
  const h = size.height * scale
  const ox = box.left + (box.width - w) / 2
  const oy = box.top + (box.height - h) / 2
  const x = Math.round((clientX - ox) / scale)
  const y = Math.round((clientY - oy) / scale)
  if (x < 0 || y < 0 || x > size.width || y > size.height) return null
  return { x: clamp(x, size.width), y: clamp(y, size.height) }
}

export function gesture(
  from: { x: number; y: number },
  to: { x: number; y: number },
  ms: number,
  slop = 12,
): StreamInput {
  if (Math.hypot(to.x - from.x, to.y - from.y) < slop) return { type: "tap", x: from.x, y: from.y }
  return { type: "swipe", x: from.x, y: from.y, x2: to.x, y2: to.y, ms: Math.min(Math.max(Math.round(ms), 50), 2000) }
}

const NAMED_KEYS: Record<string, number> = {
  Backspace: 67,
  Enter: 66,
  Tab: 61,
  Escape: KEY_BACK,
  ArrowUp: 19,
  ArrowDown: 20,
  ArrowLeft: 21,
  ArrowRight: 22,
  Delete: 112,
  Home: 122,
  End: 123,
  PageUp: 92,
  PageDown: 93,
}

export function keyInput(key: string, ctrl: boolean, meta: boolean): StreamInput | null {
  if (ctrl || meta) return null
  const code = NAMED_KEYS[key]
  if (code !== undefined) return { type: "key", code }
  if (key === "" || /^[A-Z][A-Za-z0-9]+$/.test(key)) return null
  return { type: "text", text: key }
}

interface Notice {
  type: string
  width?: number
  height?: number
  code?: string
  id?: number
  reduced?: boolean
}

export function parseNotice(data: string): Notice | null {
  try {
    const v: unknown = JSON.parse(data)
    if (typeof v !== "object" || v === null || typeof (v as Notice).type !== "string") return null
    return v as Notice
  } catch {
    return null
  }
}

/** What goes back at once, so that the server knows how late the frames before it were. */
export function markAnswer(n: Notice | null): string | null {
  return n?.type === "mark" && typeof n.id === "number" ? JSON.stringify({ type: "mark", id: n.id }) : null
}

export type StreamMode = "video" | "jpeg"

export interface DeviceStream {
  frame: string | undefined
  size: Size | undefined
  status: StreamStatus
  mode: StreamMode
  /** The connection does not carry the chosen quality. */
  reduced: boolean
  canvas: (el: HTMLCanvasElement | null) => void
  /** Answers whether there was an open stream to send it over. */
  send: (input: StreamInput) => boolean
}

export type StreamUse = "viewer" | "agent"

export const FULL_BIT_RATE = 8_000_000

export function streamPath(
  display: number,
  mode: StreamMode,
  fps: number,
  use: StreamUse = "viewer",
  full = false,
): string {
  const base = `/api/v1/device/displays/${display}`
  const query: string[] = mode === "video" ? [] : [`fps=${fps}`]
  if (full) query.push(mode === "video" ? `maxSize=0&bitRate=${FULL_BIT_RATE}` : "maxSize=0")
  if (use === "agent") query.push("use=agent")
  const path = `${base}/${mode === "video" ? "video" : "stream"}`
  return query.length ? `${path}?${query.join("&")}` : path
}

export function pickMode(screenFeature: boolean, webCodecs: boolean, fellBack: boolean): StreamMode {
  return screenFeature && webCodecs && !fellBack ? "video" : "jpeg"
}

function drawFrame(canvas: HTMLCanvasElement | null, frame: VideoFrame) {
  if (canvas) {
    if (canvas.width !== frame.displayWidth) canvas.width = frame.displayWidth
    if (canvas.height !== frame.displayHeight) canvas.height = frame.displayHeight
    canvas.getContext("2d")?.drawImage(frame, 0, 0)
  }
  frame.close()
}

/** How long the picture goes on in a tab nobody looks at. */
export const HIDDEN_MS = 10_000

export function useDeviceStream(
  display: number,
  enabled: boolean,
  screenFeature: boolean,
  fps = 8,
  use: StreamUse = "viewer",
  full = false,
): DeviceStream {
  const [frame, setFrame] = useState<string>()
  const [size, setSize] = useState<Size>()
  const [status, setStatus] = useState<StreamStatus>("connecting")
  const [reduced, setReduced] = useState(false)
  const [fellBack, setFellBack] = useState<number>()
  const ws = useRef<WebSocket | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const mode = pickMode(screenFeature, webCodecsAvailable(), fellBack === display)
  const shownPage = useShown(HIDDEN_MS)
  const url = enabled && shownPage ? streamPath(display, mode, fps, use, full) : ""
  const [shown, setShown] = useState(url)
  if (shown !== url) {
    setShown(url)
    setStatus("connecting")
    setFrame(undefined)
    setSize(undefined)
    setReduced(false)
  }
  useEffect(() => (url ? runs("picture") : undefined), [url])
  useEffect(() => {
    if (!url) return () => undefined
    let current: string | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let stopped = false
    let attempt = 0
    const open = () => {
      const sock = new WebSocket(wsUrl(url))
      sock.binaryType = mode === "video" ? "arraybuffer" : "blob"
      ws.current = sock
      let ended = false
      let player: VideoPlayer | null = null
      const fallBack = () => {
        ended = true
        setFellBack(display)
        sock.close()
      }
      sock.addEventListener("message", (ev: MessageEvent<Blob | ArrayBuffer | string>) => {
        if (typeof ev.data === "string") {
          const n = parseNotice(ev.data)
          const answer = markAnswer(n)
          if (answer !== null) {
            if (sock.readyState === WebSocket.OPEN) sock.send(answer)
            return
          }
          if (n?.type === "quality") setReduced(n.reduced === true)
          if (n?.type === "size" && n.width && n.height) setSize({ width: n.width, height: n.height })
          if (n?.type === "video") {
            player?.close()
            player = new VideoPlayer(webCodecsDecoder, {
              draw: (f) => drawFrame(canvasRef.current, f),
              keyframe: () => {
                if (sock.readyState === WebSocket.OPEN) sock.send(JSON.stringify({ type: "keyframe" }))
              },
              fatal: fallBack,
            })
            attempt = 0
            setReduced(false)
            setStatus("live")
          }
          if (n?.type === "error" && n.code === "unsupported") {
            if (mode === "video") {
              fallBack()
              return
            }
            ended = true
            setStatus("unsupported")
          }
          return
        }
        if (ev.data instanceof ArrayBuffer) {
          player?.push(ev.data)
          return
        }
        attempt = 0
        const next = URL.createObjectURL(ev.data)
        if (current) URL.revokeObjectURL(current)
        current = next
        setFrame(next)
        setStatus("live")
      })
      sock.addEventListener("close", () => {
        player?.close()
        player = null
        if (ws.current === sock) ws.current = null
        if (stopped || ended) return
        setStatus("closed")
        attempt++
        timer = setTimeout(open, Math.min(500 * 2 ** attempt, 15_000))
      })
    }
    open()
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
      ws.current?.close()
      ws.current = null
      if (current) URL.revokeObjectURL(current)
    }
  }, [url, mode, display])
  const send = (input: StreamInput) => {
    const s = ws.current
    if (s?.readyState !== WebSocket.OPEN) return false
    s.send(JSON.stringify(input))
    return true
  }
  const canvas = (el: HTMLCanvasElement | null) => {
    canvasRef.current = el
  }
  return {
    frame: url && mode === "jpeg" ? frame : undefined,
    size,
    status: url ? status : enabled ? "connecting" : "closed",
    mode,
    reduced: status === "live" && reduced,
    canvas,
    send,
  }
}
