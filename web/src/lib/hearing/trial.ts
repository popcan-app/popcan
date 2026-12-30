import type { Trial } from "./memory"
import type { Clock } from "./types"
import type { FromWorker, Parts, Spawn } from "./worker-engine"
import { RATE } from "./wire"

const LOAD_MS = 30_000
export const FIRST_MS = 5000
const RUNS = 3

/**
 * Writes a recording down once to warm up and three times for the figure. Nothing comes back when it was stopped from
 * outside, which says nothing about the device.
 */
export function tryDevice({
  spawn,
  parts,
  clip,
  clock,
  signal,
}: {
  spawn: Spawn
  parts: Parts
  clip: { sound: Int16Array; language: string; text: string }
  clock: Clock
  signal: AbortSignal
}): Promise<Trial | undefined> {
  return new Promise((resolve) => {
    const seconds = clip.sound.length / RATE
    const spent: number[] = []
    let timer: unknown
    let over = false
    const done = (t: Trial | undefined) => {
      if (over) return
      over = true
      clock.clearTimeout(timer)
      signal.removeEventListener("abort", stopped)
      worker.end()
      resolve(t)
    }
    const stopped = () => done(undefined)
    const wrong = () => done({ ms: 0, right: false })
    const run = () => {
      const phrase = spent.length + 1
      if (phrase === 1) timer = clock.setTimeout(() => done({ ms: FIRST_MS / seconds, right: true }), FIRST_MS)
      worker.post({ type: "start", phrase, language: clip.language })
      worker.post({ type: "push", phrase, sound: clip.sound })
      worker.post({ type: "end", phrase })
    }
    const read = (m: FromWorker) => {
      if (over || m.type === "words") return
      if (m.type === "failed") return wrong()
      clock.clearTimeout(timer)
      if (m.type === "phrase") {
        if (m.text !== clip.text) return wrong()
        spent.push(m.spent)
      }
      if (spent.length <= RUNS) return run()
      const middle = spent.slice(1).toSorted((a, b) => a - b)[Math.floor(RUNS / 2)] ?? 0
      done({ ms: Math.round(middle / seconds), right: true })
    }
    const worker = spawn({ message: read, error: wrong })
    if (signal.aborted) return stopped()
    signal.addEventListener("abort", stopped, { once: true })
    timer = clock.setTimeout(wrong, LOAD_MS)
    worker.post({ type: "load", ...parts }, [
      parts.program,
      parts.speech,
      parts.model,
      ...(parts.guess ? [parts.guess] : []),
    ])
  })
}
