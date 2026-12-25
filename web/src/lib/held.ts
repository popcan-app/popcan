import { useSyncExternalStore } from "react"

export interface Held<T> {
  get: () => T
  change: (next: (now: T) => T) => void
  subscribe: (listener: () => void) => () => void
}

/** Keeps what is typed while the owner looks at other pages, and lets the browser ask before the tab closes with unsaved work. */
export function held<T>(start: T, unsaved: (now: T) => boolean): Held<T> {
  const listeners = new Set<() => void>()
  let now = start
  const warnUnsaved = (e: BeforeUnloadEvent) => {
    if (unsaved(now)) e.preventDefault()
  }
  return {
    get: () => now,
    change: (next) => {
      now = next(now)
      if (unsaved(now)) window.addEventListener("beforeunload", warnUnsaved)
      else window.removeEventListener("beforeunload", warnUnsaved)
      for (const l of listeners) l()
    },
    subscribe: (listener) => {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
  }
}

export function useHeld<T>(store: Held<T>): T {
  return useSyncExternalStore(store.subscribe, store.get, store.get)
}
