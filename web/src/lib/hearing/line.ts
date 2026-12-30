/** Slower than this, a call or the phone's picture needs the whole line: 4 MiB in 4 s are about 8 Mbit/s. */
const SLOW_MS = 4000

const users = new Set<symbol>()
const waiting = new Set<() => void>()

/** Notes that a call or the phone's picture runs, until the answer is called. */
export function usesLine(): () => void {
  const id = Symbol("line")
  users.add(id)
  return () => {
    users.delete(id)
    if (users.size > 0) return
    const all = [...waiting]
    waiting.clear()
    for (const go of all) go()
  }
}

/** Waits while a slow line is in use. Before the first part nobody knows how fast it is. */
export function lineFree(msPerPart: number | undefined, signal: AbortSignal): Promise<void> {
  if (users.size === 0 || msPerPart === undefined || msPerPart < SLOW_MS) return Promise.resolve()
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
