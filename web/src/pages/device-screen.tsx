import { useRef, type KeyboardEvent, type PointerEvent } from "react"
import { gesture, keyInput, toDevice, type DeviceStream } from "../lib/device-stream"
import { ScreenFrame } from "./screen-frame"

export function DeviceScreen({
  stream,
  label,
  keys,
  onInput,
}: {
  stream: DeviceStream
  label: string
  keys: boolean
  onInput?: () => void
}) {
  const start = useRef<{ x: number; y: number; at: number } | null>(null)
  const point = (e: PointerEvent<HTMLDivElement>) => {
    if (!stream.size) return null
    const r = e.currentTarget.getBoundingClientRect()
    return toDevice(e.clientX, e.clientY, { left: r.left, top: r.top, width: r.width, height: r.height }, stream.size)
  }
  return (
    <div
      role="application"
      aria-label={label}
      tabIndex={0}
      className="relative flex size-full min-h-0 min-w-0 touch-none items-center justify-center bg-stage outline-none select-none focus-visible:ring-2 focus-visible:ring-ring"
      onPointerDown={(e) => {
        const p = point(e)
        if (!p) return
        e.currentTarget.setPointerCapture(e.pointerId)
        start.current = { ...p, at: e.timeStamp }
      }}
      onPointerUp={(e) => {
        const s = start.current
        start.current = null
        const p = point(e)
        if (!s || !p) return
        stream.send(gesture(s, p, e.timeStamp - s.at))
        onInput?.()
      }}
      onKeyDown={(e: KeyboardEvent<HTMLDivElement>) => {
        // Shift+Tab leaves the screen, so the keyboard is never caught in it.
        if (!keys || (e.key === "Tab" && e.shiftKey)) return
        const input = keyInput(e.key, e.ctrlKey, e.metaKey)
        if (!input) return
        e.preventDefault()
        stream.send(input)
        onInput?.()
      }}
    >
      <ScreenFrame stream={stream} />
    </div>
  )
}
