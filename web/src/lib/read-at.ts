import { useSyncExternalStore } from "react"

const times = new Map<string, number>()
const listeners = new Set<() => void>()

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** Notes whether the server answered with what it read before, and from when that is. */
export function heardFrom(path: string, readAt: string | null): void {
  const at = Number(readAt) || undefined
  if (times.get(path) === at) return
  if (at === undefined) times.delete(path)
  else times.set(path, at)
  for (const l of listeners) l()
}

/** From when the last answer of a path is, in Unix seconds, or nothing when it is fresh. */
export function useReadAt(path: string): number | undefined {
  const at = () => times.get(path)
  return useSyncExternalStore(subscribe, at, at)
}
