import type { DiffViewMode } from "@popcan/ui"

const KEY = "popcan.diffMode"

/** The layout the owner last picked for changes; a host that keeps no storage shows them unified. */
export function readDiffMode(storage: Pick<Storage, "getItem"> | undefined = safeStorage()): DiffViewMode {
  try {
    return storage?.getItem(KEY) === "split" ? "split" : "unified"
  } catch {
    return "unified"
  }
}

export function keepDiffMode(mode: DiffViewMode, storage: Pick<Storage, "setItem"> | undefined = safeStorage()): void {
  try {
    storage?.setItem(KEY, mode)
  } catch {
    // a card's sandbox may keep nothing; the next card starts unified
  }
}

function safeStorage(): Storage | undefined {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}
