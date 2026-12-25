import { useSyncExternalStore } from "react"
import { systemRestart, systemRestartState } from "../api/api.gen"
import { ApiError } from "../api/request"

export interface Restarting {
  /** When it was asked for, in milliseconds */
  at: number
  /** The start of the server that is ending, in Unix seconds */
  started: number
}

let now: Restarting | undefined
const listeners = new Set<() => void>()

function show(next: Restarting | undefined) {
  now = next
  for (const l of listeners) l()
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export const useRestarting = (): Restarting | undefined => useSyncExternalStore(subscribe, () => now)

/** Restarts Popcan and puts the page about it in place of the panel. A refusal is thrown and changes nothing. */
export async function restartPopcan(): Promise<void> {
  const { started } = await systemRestartState()
  await systemRestart()
  show({ at: Date.now(), started })
}

/** Whether the server that answers is a new one. One that asks for a sign-in has started again too. */
export async function cameBack(before: Restarting, signal: AbortSignal): Promise<boolean> {
  try {
    return (await systemRestartState({ signal })).started !== before.started
  } catch (e) {
    return e instanceof ApiError && e.status === 401
  }
}

export const endRestart = (): void => show(undefined)
