import { useId, useRef, useState, type ClipboardEvent, type KeyboardEvent, type PointerEvent } from "react"
import { t } from "../i18n"
import { announce } from "../lib/announcer"
import { gesture, keyInput, toDevice, type DeviceStream, type StreamInput } from "../lib/device-stream"
import { forwardsTab, releaseKey } from "../lib/prefs"
import { screenKey } from "../lib/screen-keys"
import { useShellStatus } from "../shell/status"
import { ScreenFrame } from "./screen-frame"

const META_SHIFT_ON = 1

function forwarded(e: KeyboardEvent<HTMLDivElement>): StreamInput | null {
  if (e.key === "Tab") return { type: "key", code: 61, ...(e.shiftKey ? { meta: META_SHIFT_ON } : {}) }
  return keyInput(e.key, e.ctrlKey, e.metaKey)
}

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
  const prefs = useShellStatus().data?.prefs
  const release = releaseKey(prefs)
  const tab = forwardsTab(prefs)
  const hintId = useId()
  const [active, setActive] = useState(false)
  const start = useRef<{ x: number; y: number; at: number } | null>(null)
  const point = (e: PointerEvent<HTMLDivElement>) => {
    if (!stream.size) return null
    const r = e.currentTarget.getBoundingClientRect()
    return toDevice(e.clientX, e.clientY, { left: r.left, top: r.top, width: r.width, height: r.height }, stream.size)
  }
  const keyName = t(`a11y.key.${release}`)
  const hint = !active
    ? t("a11y.screen.hint.idle", { key: keyName })
    : tab
      ? t("a11y.screen.hint.activeTab", { key: keyName })
      : t("a11y.screen.hint.active", { key: keyName })
  return (
    <div
      role="application"
      aria-label={label}
      aria-describedby={keys ? hintId : undefined}
      tabIndex={0}
      className="group relative flex size-full min-h-0 min-w-0 touch-none items-center justify-center bg-stage outline-hidden select-none focus-visible:ring-2 focus-visible:ring-ring"
      onBlur={(e) => {
        if (e.relatedTarget !== null || document.activeElement !== e.currentTarget) setActive(false)
      }}
      onPointerDown={(e) => {
        if (keys) {
          setActive(true)
          e.currentTarget.focus({ preventScroll: true })
        }
        const p = point(e)
        if (!p) return
        e.currentTarget.setPointerCapture?.(e.pointerId)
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
      onPaste={(e: ClipboardEvent<HTMLDivElement>) => {
        if (!keys || !active) return
        const text = e.clipboardData.getData("text")
        if (!text) return
        e.preventDefault()
        stream.send({ type: "text", text })
        onInput?.()
      }}
      onKeyDown={(e: KeyboardEvent<HTMLDivElement>) => {
        switch (screenKey(e, { keys, active, release, forwardTab: tab })) {
          case "start":
            e.preventDefault()
            setActive(true)
            announce(t("a11y.screen.started"))
            return
          case "release":
            e.preventDefault()
            setActive(false)
            announce(t("a11y.screen.released"))
            return
          case "forward": {
            const input = forwarded(e)
            if (!input) return
            e.preventDefault()
            stream.send(input)
            onInput?.()
            return
          }
          case "pass":
        }
      }}
    >
      <ScreenFrame stream={stream} />
      {keys ? (
        <p
          id={hintId}
          className="pointer-events-none invisible absolute inset-x-2 bottom-2 rounded-md bg-background/90 px-2 py-1 text-center text-xs text-foreground group-focus-within:visible"
        >
          {hint}
        </p>
      ) : null}
    </div>
  )
}
