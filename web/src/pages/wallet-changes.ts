import { useEffect, useEffectEvent } from "react"
import { walletChanges } from "../api/api.gen"
import { browserSchedule, changeWatcher } from "../lib/change-watcher"
import { timers, watchWidgets } from "../lib/widget-events"

export const WALLET_POLL_MS = 12_000
export const WALLET_EVENTS_PATH = "/api/v1/wallet/events"

const watcher = changeWatcher(() => walletChanges().then((c) => c.stamp), browserSchedule(WALLET_POLL_MS))

const listeners = new Set<() => void>()
let stop: (() => void) | undefined

function tell() {
  for (const l of listeners) l()
}

/** One stream for everything on the page that shows the Wallet. The stamp is asked for only while the stream is down. */
function listen(): () => void {
  let poll: (() => void) | undefined
  const live = (up: boolean) => {
    if (up) {
      poll?.()
      poll = undefined
    } else poll ??= watcher.subscribe(tell)
  }
  live(false)
  const end = watchWidgets(() => new EventSource(WALLET_EVENTS_PATH), tell, timers, live)
  return () => {
    end()
    poll?.()
  }
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  stop ??= listen()
  return () => {
    listeners.delete(listener)
    if (listeners.size > 0) return
    stop?.()
    stop = undefined
  }
}

export function useWalletChanges(onChange: () => void): void {
  const changed = useEffectEvent(onChange)
  useEffect(() => subscribe(() => changed()), [])
}
