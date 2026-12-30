import type { Answer, Clock, Engine, Phrase } from "./types"
import { RATE } from "./wire"

export const IDLE_MS = 60_000

export interface Parts {
  program: ArrayBuffer
  speech: ArrayBuffer
  guess?: ArrayBuffer
  model: ArrayBuffer
}

export type ToWorker =
  | ({ type: "load" } & Parts)
  | { type: "start"; phrase: number; language?: string; among?: string[]; live?: boolean }
  | { type: "push"; phrase: number; sound: Int16Array }
  | { type: "end"; phrase: number }
  | { type: "cancel"; phrase: number }

export type FromWorker =
  | { type: "loaded"; languages: string[]; memory: number; spent: number }
  | { type: "words"; phrase: number; text: string }
  | { type: "phrase"; phrase: number; text: string; language?: string; spent: number }
  | { type: "failed"; phrase?: number; code: "input" | "language" | "limit" | "model" | "engine"; message: string }

export interface WorkerLike {
  post(m: ToWorker, transfer?: Transferable[]): void
  end(): void
}

export interface WorkerHandlers {
  message: (m: FromWorker) => void
  /** The worker itself is gone or never began. */
  error: () => void
}

export type Spawn = (h: WorkerHandlers) => WorkerLike

/** What a phrase is heard as: one language, or one of several. Codes are those of the program. */
export interface Tongue {
  language?: string
  among?: string[]
}

export interface WorkerOptions {
  spawn: Spawn
  /** The files, and what gives back the lock that came with them. */
  parts: () => Promise<{ parts: Parts; release: () => void }>
  /**
   * Work per second of sound in ms, for each phrase. Live words cost many times that by design, so of a phrase with them
   * it is what was left to do after its end.
   */
  spent: (ms: number) => void
  crashed: () => void
  clock: Clock
}

const HANDED_OVER: ReadonlySet<string> = new Set(["language", "limit"])

interface Mine {
  phrase: Phrase
  tongue: Tongue
  live: boolean
  answer: (a: Answer) => void
  endedAt?: number
}

/** The one recogniser of this tab. It starts with a phrase, holds one model, and ends after a minute without one. */
export class Recogniser {
  private readonly o: WorkerOptions
  private worker: WorkerLike | undefined
  private ready = false
  private life = 0
  private release: (() => void) | undefined
  private mine: Mine[] = []
  private idle: unknown
  private keys = 0
  private readonly key = new Map<Mine, number>()

  constructor(o: WorkerOptions) {
    this.o = o
  }

  engine(begins: () => { tongue: Tongue; live: boolean }, answer: (a: Answer) => void): Engine {
    const all = new Map<number, Mine>()
    return {
      take: (phrase) => {
        // The program has one open phrase, and another would make it forget that one.
        if (this.mine.some((x) => !x.phrase.ended)) {
          answer({ type: "failed", phrase: phrase.n, code: "failed" })
          return
        }
        const m = { phrase, ...begins(), answer }
        all.set(phrase.n, m)
        this.take(m)
      },
      more: (p, pcm) => this.more(all.get(p.n), pcm),
      end: (p) => this.end(all.get(p.n)),
      drop: (p) => {
        const m = all.get(p.n)
        all.delete(p.n)
        if (m) this.drop(m)
      },
      close: () => {
        for (const m of all.values()) this.drop(m)
        all.clear()
      },
    }
  }

  /** Ends the worker; what it had goes to whoever is next. */
  stop(): void {
    const left = this.mine
    this.finish()
    this.fail(left)
  }

  private take(m: Mine): void {
    this.o.clock.clearTimeout(this.idle)
    this.mine.push(m)
    this.key.set(m, ++this.keys)
    if (this.worker && this.ready) {
      this.say(m)
      return
    }
    if (this.worker === undefined && this.mine.length === 1) void this.begin()
  }

  private more(m: Mine | undefined, sound: Int16Array): void {
    if (m && this.ready && this.mine.includes(m)) this.post({ type: "push", phrase: this.key.get(m)!, sound })
  }

  private end(m: Mine | undefined): void {
    if (!m || !this.mine.includes(m)) return
    m.endedAt = this.o.clock.now()
    if (this.ready) this.post({ type: "end", phrase: this.key.get(m)! })
  }

  private drop(m: Mine): void {
    if (!this.mine.includes(m)) return
    const phrase = this.key.get(m)!
    this.forget(m)
    if (m.endedAt === undefined || this.mine.length > 0) {
      if (this.ready) this.post({ type: "cancel", phrase })
      this.rest()
      return
    }
    if (this.ready) this.measure(m, this.o.clock.now() - m.endedAt)
    this.finish()
  }

  private async begin(): Promise<void> {
    const life = ++this.life
    try {
      const { parts, release } = await this.o.parts()
      if (life !== this.life) {
        release()
        return
      }
      this.release = release
      if (this.mine.length === 0) {
        this.finish()
        return
      }
      this.worker = this.o.spawn({
        message: (m) => {
          if (life === this.life) this.read(m)
        },
        error: () => {
          if (life === this.life) this.crash()
        },
      })
      const buffers = [...new Set([parts.program, parts.speech, parts.model, ...(parts.guess ? [parts.guess] : [])])]
      this.worker.post({ type: "load", ...parts }, buffers)
      this.ready = true
      for (const m of this.mine) this.say(m)
    } catch {
      if (life === this.life) this.stop()
    }
  }

  private say(m: Mine): void {
    const phrase = this.key.get(m)!
    this.post({ type: "start", phrase, ...m.tongue, live: m.live })
    for (const sound of m.phrase.chunks) this.post({ type: "push", phrase, sound })
    if (!m.phrase.ended) return
    m.endedAt ??= this.o.clock.now()
    this.post({ type: "end", phrase })
  }

  private post(m: ToWorker): void {
    this.worker?.post(m)
  }

  private read(m: FromWorker): void {
    if (m.type === "loaded") return
    const mine = this.mine.find((x) => this.key.get(x) === m.phrase)
    if (m.type === "failed" && !HANDED_OVER.has(m.code)) {
      this.crash()
      return
    }
    if (!mine) return
    const { n } = mine.phrase
    if (m.type === "words") {
      mine.answer({ type: "words", phrase: n, text: m.text })
      return
    }
    this.forget(mine)
    if (m.type === "phrase") {
      mine.answer({ type: "text", phrase: n, text: m.text.trim() })
      this.measure(mine, mine.live ? this.o.clock.now() - (mine.endedAt ?? 0) : m.spent)
    } else mine.answer({ type: "failed", phrase: n, code: "failed" })
    this.rest()
  }

  private measure(m: Mine, spent: number): void {
    const seconds = m.phrase.samples / RATE
    if (seconds >= 1) this.o.spent(spent / seconds)
  }

  private forget(m: Mine): void {
    this.mine = this.mine.filter((x) => x !== m)
    this.key.delete(m)
  }

  private rest(): void {
    if (this.mine.length > 0) return
    this.o.clock.clearTimeout(this.idle)
    this.idle = this.o.clock.setTimeout(() => this.finish(), IDLE_MS)
  }

  private crash(): void {
    const left = this.mine
    this.finish()
    this.o.crashed()
    this.fail(left)
  }

  private fail(left: readonly Mine[]): void {
    for (const m of left) m.answer({ type: "failed", phrase: m.phrase.n, code: "failed" })
  }

  private finish(): void {
    this.life++
    this.o.clock.clearTimeout(this.idle)
    this.worker?.end()
    this.worker = undefined
    this.ready = false
    this.mine = []
    this.key.clear()
    this.release?.()
    this.release = undefined
  }
}
