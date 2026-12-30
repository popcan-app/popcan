import type { Answer, Clock, Engine, HearingError, Phrase } from "./types"
import type { FromWorker, ToWorker, WorkerHandlers, WorkerLike } from "./worker-engine"

/** A clock that moves only when it is told to. */
export class FakeClock implements Clock {
  private at = 0
  private count = 0
  private readonly due = new Map<number, { at: number; f: () => void }>()

  now = () => this.at

  setTimeout = (f: () => void, ms: number) => {
    this.due.set(++this.count, { at: this.at + ms, f })
    return this.count
  }

  clearTimeout = (t: unknown) => {
    this.due.delete(t as number)
  }

  pass(ms: number): void {
    const until = this.at + ms
    for (;;) {
      const next = [...this.due].filter(([, d]) => d.at <= until).toSorted((a, b) => a[1].at - b[1].at)[0]
      if (!next) break
      this.due.delete(next[0])
      this.at = next[1].at
      next[1].f()
    }
    this.at = until
  }

  get waits(): number {
    return this.due.size
  }
}

/** An engine that answers what a test tells it to and keeps the sound it got. */
export class FakeEngine implements Engine {
  readonly got = new Map<number, number[]>()
  readonly ended: number[] = []
  readonly dropped: number[] = []
  closed = false
  private readonly answer: (a: Answer) => void

  constructor(answer: (a: Answer) => void) {
    this.answer = answer
  }

  take(p: Phrase): void {
    this.got.set(
      p.n,
      p.chunks.flatMap((c) => [...c]),
    )
    if (p.ended) this.ended.push(p.n)
  }

  more(p: Phrase, pcm: Int16Array): void {
    this.got.get(p.n)?.push(...pcm)
  }

  end(p: Phrase): void {
    this.ended.push(p.n)
  }

  drop(p: Phrase): void {
    this.dropped.push(p.n)
  }

  close(): void {
    this.closed = true
  }

  words(phrase: number, text: string): void {
    this.answer({ type: "words", phrase, text })
  }

  says(phrase: number, text: string): void {
    this.answer({ type: "text", phrase, text })
  }

  fails(phrase: number, code: HearingError = "failed"): void {
    this.answer({ type: "failed", phrase, code })
  }
}

export interface Script {
  /** Milliseconds of work per second of sound. */
  pace?: number
  /** The words it answers with. crash, hang and language are what they say instead. */
  says?: (samples: number) => string
}

/** A worker without WebAssembly that answers at once, on the next turn. */
export class FakeWorker implements WorkerLike {
  static all: FakeWorker[] = []
  readonly got: ToWorker[] = []
  over = false
  private samples = 0
  private readonly h: WorkerHandlers
  private readonly script: Script

  constructor(h: WorkerHandlers, script: Script) {
    this.h = h
    this.script = script
    FakeWorker.all.push(this)
  }

  post(m: ToWorker): void {
    this.got.push(m)
    if (m.type === "load") this.tell({ type: "loaded", languages: ["en"], memory: 1, spent: 1 })
    if (m.type === "start") this.samples = 0
    if (m.type === "push") this.samples += m.sound.length
    if (m.type !== "end") return
    const text = this.script.says?.(this.samples) ?? "said"
    if (text === "hang") return
    if (text === "crash") queueMicrotask(() => this.over || this.h.error())
    else if (text === "language") this.tell({ type: "failed", phrase: m.phrase, code: "language", message: "" })
    else
      this.tell({ type: "phrase", phrase: m.phrase, text, spent: ((this.script.pace ?? 100) * this.samples) / 16_000 })
  }

  end(): void {
    this.over = true
  }

  words(phrase: number, text: string): void {
    this.tell({ type: "words", phrase, text })
  }

  private tell(m: FromWorker): void {
    queueMicrotask(() => this.over || this.h.message(m))
  }
}
