import { useSyncExternalStore } from "react"
import { systemReset } from "../api/api.gen"
import { forgetText } from "./kept-text"

let erased = false
const listeners = new Set<() => void>()

function show(next: boolean) {
  erased = next
  for (const l of listeners) l()
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export const useErased = (): boolean => useSyncExternalStore(subscribe, () => erased)

/** Erases everything Popcan keeps and puts the page about it in place of the panel. A refusal is thrown. */
export async function erasePopcan(): Promise<void> {
  await systemReset({ confirm: "reset" })
  forgetText()
  show(true)
}

export const testing = { clear: () => show(false) }
