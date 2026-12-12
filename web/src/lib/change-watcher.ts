import { useEffect, useEffectEvent } from "react"

export interface Schedule {
  every: (tick: () => void) => () => void
  visible: () => boolean
}

export interface ChangeWatcher {
  subscribe: (onChange: () => void) => () => void
}

export function changeWatcher(stamp: () => Promise<string>, schedule: Schedule): ChangeWatcher {
  const listeners = new Set<() => void>()
  let last: string | undefined
  let stop: (() => void) | undefined
  let run = 0
  const check = (gen: number) => {
    if (!schedule.visible()) return
    stamp().then(
      (s) => {
        if (gen !== run) return
        const changed = last !== undefined && s !== last
        last = s
        if (changed) for (const l of listeners) l()
      },
      () => undefined,
    )
  }
  return {
    subscribe(onChange) {
      listeners.add(onChange)
      if (!stop) {
        const gen = ++run
        stop = schedule.every(() => check(gen))
        check(gen)
      }
      return () => {
        listeners.delete(onChange)
        if (listeners.size === 0 && stop) {
          stop()
          stop = undefined
          last = undefined
          run++
        }
      }
    },
  }
}

export function browserSchedule(ms: number): Schedule {
  return {
    every(tick) {
      const id = setInterval(tick, ms)
      const onVisible = () => {
        if (document.visibilityState === "visible") tick()
      }
      document.addEventListener("visibilitychange", onVisible)
      return () => {
        clearInterval(id)
        document.removeEventListener("visibilitychange", onVisible)
      }
    },
    visible: () => document.visibilityState === "visible",
  }
}

export function useChanges(watcher: ChangeWatcher, onChange: () => void): void {
  const changed = useEffectEvent(onChange)
  useEffect(() => watcher.subscribe(() => changed()), [watcher])
}
