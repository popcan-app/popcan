export type Setting = "auto" | "device" | "server"

export interface Trial {
  /** Work per second of sound. */
  ms: number
  /** It wrote the words it should. */
  right: boolean
}

export interface Kept {
  setting: Setting
  /** The owner pressed the button for this phone or tablet. */
  pressed: boolean
  /** The microphone or captions were used once in this browser. */
  used: boolean
  /** By the checksums of model and program and the version of the browser. */
  trials: Record<string, Trial>
  /** Work per second of sound of the last phrases. */
  recent: number[]
  /** A day on which it became too slow. */
  slow?: string
  crashes?: { key: string; day: string; count: number }
  /** The day the server was told that speech was heard here. */
  told?: string
}

const KEY = "popcan.hearing"
const RECENT = 5
const SLOW_MS = 400
const SLOW_PHRASES = 3
export const CRASHES = 2

const fresh = (): Kept => ({ setting: "auto", pressed: false, used: false, trials: {}, recent: [] })

const text = (v: unknown) => (typeof v === "string" ? v : undefined)
const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v)

export function readKept(raw: string | null): Kept {
  let o: unknown
  try {
    o = JSON.parse(raw ?? "")
  } catch {
    return fresh()
  }
  if (!isRecord(o)) return fresh()
  const trials: Record<string, Trial> = {}
  if (isRecord(o["trials"]))
    for (const [key, t] of Object.entries(o["trials"]))
      if (isRecord(t) && typeof t["ms"] === "number" && typeof t["right"] === "boolean")
        trials[key] = { ms: t["ms"], right: t["right"] }
  const c = o["crashes"]
  return {
    setting: o["setting"] === "device" || o["setting"] === "server" ? o["setting"] : "auto",
    pressed: o["pressed"] === true,
    used: o["used"] === true,
    trials,
    recent: Array.isArray(o["recent"]) ? o["recent"].filter((n) => typeof n === "number").slice(-RECENT) : [],
    slow: text(o["slow"]),
    crashes:
      isRecord(c) && typeof c["key"] === "string" && typeof c["day"] === "string" && typeof c["count"] === "number"
        ? { key: c["key"], day: c["day"], count: c["count"] }
        : undefined,
    told: text(o["told"]),
  }
}

/** After a phrase: three slow ones of five end the work here for the day, and the next day it is tried anew. */
export function afterPhrase(k: Kept, ms: number, day: string): Kept {
  const recent = [...k.recent, Math.round(ms)].slice(-RECENT)
  if (recent.filter((n) => n > SLOW_MS).length < SLOW_PHRASES) return { ...k, recent }
  return { ...k, recent: [], slow: day, trials: {} }
}

/** After a crash: two in a day end the work here until model or program are others. */
export function afterCrash(k: Kept, key: string, day: string): Kept {
  const c = k.crashes
  if (c?.key === key && c.count >= CRASHES) return k
  return { ...k, crashes: { key, day, count: c?.key === key && c.day === day ? c.count + 1 : 1 } }
}

export const crashed = (k: Kept, key: string): boolean => k.crashes?.key === key && k.crashes.count >= CRASHES

export const dayOf = (d: Date): string =>
  [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-")

/** What this browser keeps about hearing. Another tab may change it. */
export class Memory {
  private kept: Kept
  private readonly storage: Pick<Storage, "getItem" | "setItem"> | undefined

  constructor(storage: Pick<Storage, "getItem" | "setItem"> | undefined) {
    this.storage = storage
    this.kept = this.read()
  }

  get(): Kept {
    return this.kept
  }

  reload(): void {
    this.kept = this.read()
  }

  change(f: (k: Kept) => Kept): void {
    this.reload()
    this.kept = f(this.kept)
    try {
      this.storage?.setItem(KEY, JSON.stringify(this.kept))
    } catch {
      return
    }
  }

  private read(): Kept {
    if (!this.storage) return this.kept ?? fresh()
    try {
      return readKept(this.storage.getItem(KEY))
    } catch {
      return this.kept ?? fresh()
    }
  }
}

export function browserStorage(): Storage | undefined {
  try {
    return localStorage
  } catch {
    return undefined
  }
}
