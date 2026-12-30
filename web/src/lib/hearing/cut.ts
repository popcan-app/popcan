import { CAPTION_END_MS, CAPTION_MAX_MS, FRAME_SAMPLES, MAX_PHRASE, RATE } from "./wire"

const FRAME_MS = 20
const PRE_ROLL_MS = 300
const START_MS = 60
const SHORTEST_MS = 200
const LEAST_PAUSE_MS = 100
const QUIETEST = 300
const OVER_ROOM = 3
const ROOM_RISE = 0.02
const ROOM_FALL = 0.2
const ROOM_CREEP = 0.001

export const CAPTION_CUT = { endMs: CAPTION_END_MS, maxMs: CAPTION_MAX_MS }

export type Step = { type: "start" } | { type: "sound"; pcm: Int16Array } | { type: "end"; kept: boolean }

export function joined(parts: readonly Int16Array[]): Int16Array<ArrayBuffer> {
  const out = new Int16Array(parts.reduce((n, p) => n + p.length, 0))
  let at = 0
  for (const p of parts) {
    out.set(p, at)
    at += p.length
  }
  return out
}

function loudness(frame: Int16Array): number {
  let sum = 0
  for (const v of frame) sum += v * v
  return Math.sqrt(sum / frame.length)
}

/** Finds where phrases begin and end by the loudness of frames of 20 ms. The rule is that of the speech contract. */
export class Cutter {
  private rest = new Int16Array(0)
  private before: Int16Array[] = []
  private room = 0
  private loudInRow = 0
  private quietMs = 0
  private spokenMs = 0
  private samples = 0
  private speaking = false
  private readonly endMs: number
  private readonly longest: number

  constructor({ endMs, maxMs }: { endMs: number; maxMs?: number }) {
    this.endMs = Math.max(endMs, LEAST_PAUSE_MS)
    this.longest = maxMs ? Math.min((maxMs * RATE) / 1000, MAX_PHRASE) : MAX_PHRASE
  }

  push(pcm: Int16Array): Step[] {
    const all = joined([this.rest, pcm])
    const steps: Step[] = []
    let sound: Int16Array[] = []
    const flush = () => {
      if (sound.length) steps.push({ type: "sound", pcm: joined(sound) })
      sound = []
    }
    let at = 0
    for (; at + FRAME_SAMPLES <= all.length; at += FRAME_SAMPLES) {
      const frame = all.slice(at, at + FRAME_SAMPLES)
      const loud = this.hears(frame)
      if (!this.speaking) {
        if (!this.begins(frame, loud)) continue
        steps.push({ type: "start" })
        sound = this.before
        this.before = []
        continue
      }
      sound.push(frame)
      this.samples += FRAME_SAMPLES
      if (loud) {
        this.quietMs = 0
        this.spokenMs += FRAME_MS
      } else this.quietMs += FRAME_MS
      if (this.quietMs < this.endMs && this.samples < this.longest) continue
      flush()
      steps.push({ type: "end", kept: this.finish() })
    }
    flush()
    this.rest = all.slice(at)
    return steps
  }

  /** Ends the phrase that is being said. */
  end(): Step[] {
    const steps: Step[] = this.speaking ? [{ type: "end", kept: this.finish() }] : []
    this.reset()
    return steps
  }

  /** Forgets the phrase and the last sound, and keeps what is known of the room. */
  reset(): void {
    this.rest = new Int16Array(0)
    this.before = []
    this.finish()
  }

  private hears(frame: Int16Array): boolean {
    const l = loudness(frame)
    const loud = l > Math.max(QUIETEST, this.room * OVER_ROOM)
    if (loud) this.room += (l - this.room) * ROOM_CREEP
    else if (this.room === 0) this.room = l
    else this.room += (l - this.room) * (l < this.room ? ROOM_FALL : ROOM_RISE)
    return loud
  }

  private begins(frame: Int16Array, loud: boolean): boolean {
    this.before.push(frame)
    if (this.before.length * FRAME_MS > PRE_ROLL_MS) this.before.shift()
    this.loudInRow = loud ? this.loudInRow + 1 : 0
    if (this.loudInRow * FRAME_MS < START_MS) return false
    this.speaking = true
    this.quietMs = 0
    this.spokenMs = this.loudInRow * FRAME_MS
    this.samples = this.before.length * FRAME_SAMPLES
    return true
  }

  private finish(): boolean {
    const kept = this.spokenMs >= SHORTEST_MS
    this.speaking = false
    this.loudInRow = 0
    this.quietMs = 0
    this.spokenMs = 0
    this.samples = 0
    return kept
  }
}
