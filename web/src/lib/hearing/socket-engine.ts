import type { Answer, Clock, Engine, HearingError, Phrase } from "./types"
import { MAX_SOUND, readListening, sent, type Use } from "./wire"

export const RETRY_MS = [500, 1000, 2000, 4000] as const

const CHUNK = MAX_SOUND / 2

export interface Line {
  readonly readyState: number
  send(data: string | Int16Array<ArrayBuffer>): void
  close(): void
}

export interface LineHandlers {
  open: () => void
  message: (data: unknown) => void
  close: () => void
}

export type Connect = (h: LineHandlers) => Line

const OPEN = 1

/** Has the server write phrases down. After a broken line it sends those without an answer again, from their first sample. */
export class SocketEngine implements Engine {
  private readonly use: Use
  private readonly connect: Connect
  private readonly answer: (a: Answer) => void
  private readonly clock: Clock
  private line: Line | undefined
  private mine: Phrase[] = []
  private tries = 0
  private timer: unknown

  constructor(use: Use, connect: Connect, answer: (a: Answer) => void, clock: Clock) {
    this.use = use
    this.connect = connect
    this.answer = answer
    this.clock = clock
  }

  take(p: Phrase): void {
    this.mine.push(p)
    if (this.line?.readyState !== OPEN) {
      this.open()
      return
    }
    this.say(p)
    // A start makes the server forget the phrase that was being said.
    const cut = p.ended && this.mine.find((x) => !x.ended)
    if (cut) this.say(cut)
  }

  more(_: Phrase, pcm: Int16Array): void {
    if (this.line?.readyState === OPEN) this.sound(pcm)
  }

  end(): void {
    if (this.line?.readyState === OPEN) this.line.send(sent({ type: "end" }))
  }

  drop(p: Phrase): void {
    if (!this.mine.includes(p)) return
    this.mine = this.mine.filter((x) => x !== p)
    if (this.mine.length === 0 && this.line?.readyState === OPEN) this.line.send(sent({ type: "cancel" }))
  }

  close(): void {
    this.clock.clearTimeout(this.timer)
    this.mine = []
    const line = this.line
    this.line = undefined
    line?.close()
  }

  private open(): void {
    if (this.line || this.timer !== undefined) return
    const line = this.connect({
      open: () => {
        if (this.line !== line) return
        for (const p of this.mine.toSorted((a, b) => Number(b.ended) - Number(a.ended) || a.n - b.n)) this.say(p)
      },
      message: (data) => {
        if (this.line === line && typeof data === "string") this.read(data)
      },
      close: () => {
        if (this.line !== line) return
        this.line = undefined
        this.lost()
      },
    })
    this.line = line
  }

  private lost(): void {
    if (this.mine.length === 0) return
    const wait = RETRY_MS[this.tries++]
    if (wait === undefined) {
      this.tries = 0
      this.fail(this.mine, "closed")
      return
    }
    this.timer = this.clock.setTimeout(() => {
      this.timer = undefined
      if (this.mine.length > 0) this.open()
    }, wait)
  }

  private fail(all: readonly Phrase[], code: HearingError): void {
    this.mine = this.mine.filter((p) => !all.includes(p))
    for (const p of all) this.answer({ type: "failed", phrase: p.n, code })
  }

  private say(p: Phrase): void {
    this.line?.send(sent({ type: "start", phrase: p.n, use: this.use }))
    for (const c of p.chunks) this.sound(c)
    if (p.ended) this.end()
  }

  private sound(pcm: Int16Array): void {
    for (let i = 0; i < pcm.length; i += CHUNK) this.line?.send(pcm.slice(i, i + CHUNK))
  }

  private read(raw: string): void {
    const m = readListening(raw)
    if (!m) return
    this.tries = 0
    if (m.type === "ready" || m.type === "heard") return
    if (m.type === "error" && m.phrase === undefined) {
      this.fail(this.mine, m.code)
      return
    }
    const p = this.mine.find((x) => x.n === m.phrase)
    if (!p) return
    if (m.type === "partial") {
      this.answer({ type: "words", phrase: p.n, text: m.text })
      return
    }
    if (m.type === "error") {
      this.fail([p], m.code)
      return
    }
    this.mine = this.mine.filter((x) => x !== p)
    this.answer({ type: "text", phrase: p.n, text: m.type === "nothing" ? "" : m.text })
  }
}
