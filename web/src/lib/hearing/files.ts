import type { SpeechAsset } from "../../api/api.gen"
import { FILES_PATH } from "./wire"

export const CACHE = "popcan.speech"
export const PART_BYTES = 4 << 20

const RETRY_MS = [1000, 5000, 15_000, 60_000] as const

export type Store = Pick<Cache, "match" | "put" | "delete" | "keys">

export interface FilesDeps {
  open: () => Promise<Store>
  /** Deletes all of it. */
  clear: () => Promise<void>
  fetch: (path: string, init: RequestInit) => Promise<Response>
  digest: (data: ArrayBuffer) => Promise<ArrayBuffer>
  /** Resolves once the line is free enough for the next part. */
  free: (msPerPart: number | undefined, signal: AbortSignal) => Promise<void>
  sleep: (ms: number, signal: AbortSignal) => Promise<void>
  now: () => number
}

const addressOf = (a: SpeechAsset) => FILES_PATH + a.sha256
const partOf = (a: SpeechAsset, at: number) => `${addressOf(a)}?from=${at}`
const sizeOf = (a: SpeechAsset, at: number) => Math.min(PART_BYTES, a.bytes - at)

const hex = (b: ArrayBuffer) => [...new Uint8Array(b)].map((x) => x.toString(16).padStart(2, "0")).join("")

export const total = (all: readonly SpeechAsset[]): number => all.reduce((n, a) => n + a.bytes, 0)

export const unique = (all: readonly SpeechAsset[]): SpeechAsset[] => [
  ...new Map(all.map((a) => [a.sha256, a])).values(),
]

/** The files of the recogniser in this browser. They come in parts, so that a break costs one part and not all. */
export class Files {
  private readonly d: FilesDeps

  constructor(d: FilesDeps) {
    this.d = d
  }

  /** The bytes that are here of each file. A file counts whole only once its checksum was right. */
  async have(all: readonly SpeechAsset[]): Promise<{ bytes: number; whole: boolean }> {
    const cache = await this.d.open()
    const here = new Set((await cache.keys()).map((r) => pathOf(r.url)))
    let bytes = 0
    let whole = true
    for (const a of unique(all)) {
      if (here.has(addressOf(a))) {
        bytes += a.bytes
        continue
      }
      whole = false
      for (let at = 0; at < a.bytes; at += PART_BYTES) if (here.has(partOf(a, at))) bytes += sizeOf(a, at)
    }
    return { bytes, whole }
  }

  /** Reads a file and compares it once more, since a browser may have lost or cut it. */
  async read(a: SpeechAsset): Promise<ArrayBuffer | undefined> {
    const cache = await this.d.open()
    const data = await (await cache.match(addressOf(a)))?.arrayBuffer()
    if (data && (await this.right(a, data))) return data
    await cache.delete(addressOf(a))
    return undefined
  }

  /** Fetches what is missing and deletes files nobody wants any more. */
  async fetch(all: readonly SpeechAsset[], progress: () => void, signal: AbortSignal): Promise<void> {
    const cache = await this.d.open()
    const wanted = unique(all)
    const paths = wanted.map(addressOf)
    for (const r of await cache.keys()) if (!paths.some((p) => pathOf(r.url).startsWith(p))) await cache.delete(r)
    let pace: number | undefined
    for (const a of wanted) {
      if (await cache.match(addressOf(a))) continue
      const parts: Blob[] = []
      for (let at = 0; at < a.bytes; at += PART_BYTES) {
        const kept = await (await cache.match(partOf(a, at)))?.blob()
        if (kept?.size === sizeOf(a, at)) {
          parts.push(kept)
          continue
        }
        await this.d.free(pace, signal)
        const from = this.d.now()
        const part = await this.part(a, at, signal)
        pace = ((this.d.now() - from) * PART_BYTES) / part.size
        await cache.put(partOf(a, at), new Response(part))
        parts.push(part)
        progress()
      }
      const data = await new Blob(parts).arrayBuffer()
      const right = await this.right(a, data)
      if (right) await cache.put(addressOf(a), new Response(data))
      for (let at = 0; at < a.bytes; at += PART_BYTES) await cache.delete(partOf(a, at))
      progress()
      if (!right) throw new Error(`${a.file} is not the file of the list`)
    }
  }

  clear(): Promise<void> {
    return this.d.clear()
  }

  private async right(a: SpeechAsset, data: ArrayBuffer): Promise<boolean> {
    return data.byteLength === a.bytes && hex(await this.d.digest(data)) === a.sha256
  }

  private async part(a: SpeechAsset, at: number, signal: AbortSignal): Promise<Blob> {
    const size = sizeOf(a, at)
    for (let tries = 0; ; tries++) {
      signal.throwIfAborted()
      try {
        const r = await this.d.fetch(addressOf(a), {
          headers: { Range: `bytes=${at}-${at + size - 1}` },
          cache: "no-store",
          signal,
        })
        if (r.status === 206) {
          const b = await r.blob()
          if (b.size === size) return b
        } else if (r.status === 200) {
          const b = await r.blob()
          if (b.size === a.bytes) return b.slice(at, at + size)
        } else if (r.status >= 400 && r.status < 500) throw new Gone(`${a.file}: ${r.status}`)
      } catch (e) {
        if (e instanceof Gone || signal.aborted) throw e
      }
      const wait = RETRY_MS[Math.min(tries, RETRY_MS.length - 1)] ?? 0
      await this.d.sleep(wait, signal)
    }
  }
}

class Gone extends Error {}

const pathOf = (url: string): string => {
  const u = new URL(url, "http://localhost")
  return u.pathname + u.search
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const stop = () => {
      clearTimeout(t)
      reject(signal.reason as Error)
    }
    const t = setTimeout(() => {
      signal.removeEventListener("abort", stop)
      resolve()
    }, ms)
    signal.addEventListener("abort", stop, { once: true })
  })
}

export const browserFiles = (free: FilesDeps["free"]): FilesDeps => ({
  open: () => caches.open(CACHE),
  clear: async () => {
    await caches.delete(CACHE)
  },
  fetch: (path, init) => fetch(path, init),
  digest: (data) => crypto.subtle.digest("SHA-256", data),
  free,
  sleep,
  now: () => performance.now(),
})
