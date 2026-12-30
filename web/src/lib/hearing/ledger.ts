import { joined } from "./cut"
import type { Answer, Clock, Engine, Heard, HearingError, Phrase, Place } from "./types"
import { MAX_PHRASE, MAX_WAITING } from "./wire"

export const KEEP_MS = 60_000

export interface LedgerOptions {
  engines: Readonly<Record<Place, (answer: (a: Answer) => void) => Engine>>
  /** Where the next phrase begins. */
  place: () => Place
  /** How long after its end a phrase may take on the device before the server gets it as well. */
  patience: (samples: number) => number
  on: (e: Heard) => void
  clock: Clock
}

type Result = { type: "phrase"; text: string } | { type: "failed"; code: HearingError }

interface Entry {
  sound: Phrase
  /** Who writes it down now. The last one also says its live words. */
  at: Place[]
  result?: Result
  /** Nobody could go on with it while it was still being said. */
  broken?: HearingError
  late?: unknown
  limit?: unknown
}

/**
 * Keeps each phrase until it has its text, moves one to the server when the device fails or is late, and gives the texts
 * out once each and in the order the phrases were said.
 */
export class Ledger {
  private readonly o: LedgerOptions
  private readonly engines: Partial<Record<Place, Engine>> = {}
  private entries: Entry[] = []
  private failed: Entry[] = []
  private open: Entry | undefined
  private count = 0
  private last: Place | undefined
  private closed = false

  constructor(o: LedgerOptions) {
    this.o = o
  }

  begin(): void {
    if (this.closed) return
    if (this.open) this.end()
    const e: Entry = { sound: { n: ++this.count, chunks: [], samples: 0, ended: false }, at: [] }
    this.open = e
    this.entries.push(e)
    this.give(e, this.o.place())
  }

  push(pcm: Int16Array): void {
    let rest = pcm
    while (this.open && rest.length > 0) {
      const { sound, at } = this.open
      const part = rest.slice(0, MAX_PHRASE - sound.samples)
      sound.chunks.push(part)
      sound.samples += part.length
      for (const p of at) this.engine(p).more(sound, part)
      rest = rest.subarray(part.length)
      if (sound.samples < MAX_PHRASE) return
      this.end()
      if (rest.length > 0) this.begin()
    }
  }

  end(): void {
    const e = this.open
    if (!e) return
    this.open = undefined
    e.sound.ended = true
    if (this.entries.filter((x) => x.sound.ended && !x.result).length > MAX_WAITING) {
      this.leave(e)
      this.settle(e, { type: "failed", code: "busy" })
      return
    }
    if (e.broken) {
      this.settle(e, { type: "failed", code: e.broken })
      return
    }
    for (const p of e.at) this.engine(p).end(e.sound)
    this.wait(e)
  }

  /** The phrase that is being said was none. */
  forget(): void {
    const e = this.open
    if (!e) return
    this.open = undefined
    this.leave(e)
    this.entries = this.entries.filter((x) => x !== e)
    this.flush()
  }

  cancel(): void {
    this.open = undefined
    const all = this.entries
    this.entries = []
    for (const e of all) if (!e.result) this.leave(e)
    for (const e of this.failed) this.rest(e)
    this.failed = []
  }

  again(): boolean {
    const all = this.failed
    this.failed = []
    for (const e of all) {
      this.rest(e)
      e.result = e.broken = undefined
      this.entries.push(e)
    }
    this.entries.sort((a, b) => a.sound.n - b.sound.n)
    for (const e of all) {
      this.give(e, "server")
      this.wait(e)
    }
    return all.length > 0
  }

  /** The device may not go on: what it has not written down yet goes to the server. */
  leaveDevice(): void {
    for (const e of this.entries) if (!e.result && e.at.includes("device")) this.move(e)
  }

  close(): void {
    this.closed = true
    this.cancel()
    for (const e of Object.values(this.engines)) e.close()
  }

  private engine(p: Place): Engine {
    return (this.engines[p] ??= this.o.engines[p]((a) => this.answered(p, a)))
  }

  private give(e: Entry, p: Place): void {
    e.at.push(p)
    if (p !== this.last) {
      this.last = p
      this.o.on({ type: "place", place: p })
    }
    this.engine(p).take(e.sound)
  }

  private move(e: Entry): void {
    this.o.clock.clearTimeout(e.late)
    this.engine("device").drop(e.sound)
    e.at = e.at.filter((p) => p !== "device")
    if (!e.at.includes("server")) this.give(e, "server")
  }

  private wait(e: Entry): void {
    const { clock, patience } = this.o
    if (e.at.includes("device"))
      e.late = clock.setTimeout(() => {
        if (!e.result && !e.at.includes("server")) this.give(e, "server")
      }, patience(e.sound.samples))
    e.limit = clock.setTimeout(() => {
      this.leave(e)
      this.settle(e, { type: "failed", code: "timeout" })
    }, KEEP_MS)
  }

  private rest(e: Entry): void {
    this.o.clock.clearTimeout(e.late)
    this.o.clock.clearTimeout(e.limit)
  }

  private leave(e: Entry): void {
    this.rest(e)
    for (const p of e.at) this.engine(p).drop(e.sound)
    e.at = []
  }

  private answered(p: Place, a: Answer): void {
    const e = this.entries.find((x) => x.sound.n === a.phrase)
    if (!e || e.result || !e.at.includes(p)) return
    if (a.type === "words") {
      if (e.at.at(-1) === p) this.o.on(a)
      return
    }
    if (a.type === "text") {
      if (!e.sound.ended) return
      e.at = e.at.filter((x) => x !== p)
      this.leave(e)
      this.settle(e, { type: "phrase", text: a.text })
      return
    }
    if (p === "device") {
      this.move(e)
      return
    }
    e.at = e.at.filter((x) => x !== p)
    if (e.at.length > 0) return
    this.rest(e)
    if (e.sound.ended) this.settle(e, { type: "failed", code: a.code })
    else e.broken = a.code
  }

  private settle(e: Entry, r: Result): void {
    e.result = r
    this.flush()
  }

  private flush(): void {
    while (this.entries[0]?.result) {
      const e = this.entries.shift()!
      const phrase = e.sound.n
      if (e.result!.type === "failed" && !this.closed) this.keep(e)
      this.o.on({ ...e.result!, phrase })
    }
  }

  private keep(e: Entry): void {
    e.sound.chunks.splice(0, e.sound.chunks.length, joined(e.sound.chunks))
    e.limit = this.o.clock.setTimeout(() => {
      this.failed = this.failed.filter((x) => x !== e)
    }, KEEP_MS)
    this.failed.push(e)
    for (const old of this.failed.splice(0, Math.max(0, this.failed.length - MAX_WAITING))) this.rest(old)
  }
}
