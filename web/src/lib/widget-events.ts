import { useEffect, useEffectEvent } from "react"

export const EVENTS_PATH = "/api/v1/widgets/events"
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

/** Calls onChange soon after a widget changed on the server, when the connection is lost and when it is back. */
export function watchWidgets(open: () => Source, onChange: () => void, clock: Clock): () => void {
  let source: Source | undefined
  let soon: (() => void) | undefined
  let again: (() => void) | undefined
  let down = false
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
      if (down) change()
      down = false
    })
    s.addEventListener("error", () => {
      if (!down) change()
      down = true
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

const timers: Clock = {
  after: (ms, f) => {
    const id = setTimeout(f, ms)
    return () => clearTimeout(id)
  },
}

export function useWidgetEvents(onChange: () => void) {
  const changed = useEffectEvent(onChange)
  useEffect(
    () =>
      watchWidgets(
        () => new EventSource(EVENTS_PATH),
        () => changed(),
        timers,
      ),
    [],
  )
}
