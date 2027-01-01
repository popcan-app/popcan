import { useEffect, useEffectEvent, useState } from "react"

export const EVENTS_PATH = "/api/v1/widgets/events"
export const APPS_EVENTS_PATH = "/api/v1/apps/events"
const QUIET_MS = 250
const AGAIN_MS = 30_000

export interface Source {
  addEventListener: (type: string, f: () => void) => void
  readonly readyState: number
  close: () => void
}

export interface Clock {
  after: (ms: number, f: () => void) => () => void
}

const CLOSED = 2

/** Calls onChange soon after something changed on the server, when the stream first opens, when the connection is lost and when it is back; onLive says whether the stream is up. */
export function watchWidgets(
  open: () => Source,
  onChange: () => void,
  clock: Clock,
  onLive?: (live: boolean) => void,
): () => void {
  let source: Source | undefined
  let soon: (() => void) | undefined
  let again: (() => void) | undefined
  let down = false
  let opened = false
  const change = () => {
    soon ??= clock.after(QUIET_MS, () => {
      soon = undefined
      onChange()
    })
  }
  const connect = () => {
    const s = open()
    source = s
    s.addEventListener("changed", change)
    s.addEventListener("open", () => {
      if (down || !opened) change()
      down = false
      opened = true
      onLive?.(true)
    })
    s.addEventListener("error", () => {
      if (!down) change()
      down = true
      onLive?.(false)
      // The browser comes back by itself after a lost connection, but not after a refusal.
      if (s.readyState === CLOSED) again ??= clock.after(AGAIN_MS, reconnect)
    })
  }
  const reconnect = () => {
    again = undefined
    source?.close()
    connect()
  }
  connect()
  return () => {
    source?.close()
    soon?.()
    again?.()
  }
}

export const timers: Clock = {
  after: (ms, f) => {
    const id = setTimeout(f, ms)
    return () => clearTimeout(id)
  },
}

/** Listens while path is set; answers whether the stream is up, so polling can slow down. */
export function useServerEvents(path: string | undefined, onChange: () => void): boolean {
  const changed = useEffectEvent(onChange)
  const [live, setLive] = useState<{ path?: string; up: boolean }>({ up: false })
  useEffect(() => {
    if (!path) return undefined
    return watchWidgets(
      () => new EventSource(path),
      () => changed(),
      timers,
      (up) => setLive({ path, up }),
    )
  }, [path])
  return live.path === path && live.up
}

export function chatEventsPath(chat: string): string {
  return `/api/v1/agent/chats/${encodeURIComponent(chat)}/events`
}

export function useWidgetEvents(onChange: () => void) {
  useServerEvents(EVENTS_PATH, onChange)
}
