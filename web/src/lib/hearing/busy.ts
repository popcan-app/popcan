/** Slower than this, a call or the phone's picture needs the whole line: 4 MiB in 4 s are about 8 Mbit/s. */
const SLOW_MS = 4000

type Work = "call" | "picture" | "captions"

const users = new Map<symbol, Work>()
const waiting = new Set<() => void>()

const needsLine = () => [...users.values()].some((w) => w !== "captions")

/** Whether a call or captions run, beside which no device is tried. */
export const isHearing = (): boolean => [...users.values()].some((w) => w !== "picture")

/** Notes that a call, the phone's picture or its captions run, until the answer is called. */
export function runs(work: Work): () => void {
  const id = Symbol(work)
  users.set(id, work)
  return () => {
    users.delete(id)
    if (needsLine()) return
    const all = [...waiting]
    waiting.clear()
    for (const go of all) go()
  }
}

/** Waits while a slow line is in use. Before the first part nobody knows how fast it is. */
export function lineFree(msPerPart: number | undefined, signal: AbortSignal): Promise<void> {
  if (!needsLine() || msPerPart === undefined || msPerPart < SLOW_MS) return Promise.resolve()
  return new Promise((resolve, reject) => {
    const go = () => {
      signal.removeEventListener("abort", stop)
      resolve()
    }
    const stop = () => {
      waiting.delete(go)
      reject(signal.reason as Error)
    }
    waiting.add(go)
    signal.addEventListener("abort", stop, { once: true })
  })
}
