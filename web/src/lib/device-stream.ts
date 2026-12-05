import { useEffect, useRef, useState } from "react"
import { wsUrl } from "../api/request"

export const KEY_BACK = 4
export const KEY_HOME = 3
export const KEY_POWER = 26
export const KEY_RECENTS = 187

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

export function toDevice(clientX: number, clientY: number, box: Box, size: Size): { x: number; y: number } | null {
  if (box.width <= 0 || box.height <= 0 || size.width <= 0 || size.height <= 0) return null
  const scale = Math.min(box.width / size.width, box.height / size.height)
  const w = size.width * scale
  const h = size.height * scale
  const ox = box.left + (box.width - w) / 2
  const oy = box.top + (box.height - h) / 2
  const x = (clientX - ox) / scale
  const y = (clientY - oy) / scale
  if (x < 0 || y < 0 || x >= size.width || y >= size.height) return null
  return { x: Math.round(x), y: Math.round(y) }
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

export interface DeviceStream {
  frame: string | undefined
  size: Size | undefined
  status: StreamStatus
  send: (input: StreamInput) => void
}

export function useDeviceStream(device: string | undefined, display: number, enabled: boolean, fps = 8): DeviceStream {
  const [frame, setFrame] = useState<string>()
  const [size, setSize] = useState<Size>()
  const [status, setStatus] = useState<StreamStatus>("connecting")
  const ws = useRef<WebSocket | null>(null)
  const url =
    device && enabled ? `/api/v1/devices/${encodeURIComponent(device)}/displays/${display}/stream?fps=${fps}` : ""
  useEffect(() => {
    if (!url) return () => undefined
    let current: string | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let stopped = false
    let attempt = 0
    const open = () => {
      const sock = new WebSocket(wsUrl(url))
      sock.binaryType = "blob"
      ws.current = sock
      let unsupported = false
      sock.addEventListener("message", (ev: MessageEvent<Blob | string>) => {
        if (typeof ev.data === "string") {
          const n = parseNotice(ev.data)
          if (n?.type === "size" && n.width && n.height) setSize({ width: n.width, height: n.height })
          if (n?.type === "error" && n.code === "unsupported") {
            unsupported = true
            setStatus("unsupported")
          }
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
        ws.current = null
        if (stopped || unsupported) return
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
  }, [url])
  const send = (input: StreamInput) => {
    const s = ws.current
    if (s && s.readyState === WebSocket.OPEN) s.send(JSON.stringify(input))
  }
  return { frame: url ? frame : undefined, size, status: url ? status : "closed", send }
}
