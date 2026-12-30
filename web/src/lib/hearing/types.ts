import type { VoiceError } from "../voice-socket"
import type { Place, Use } from "./wire"

export type { Place, Use } from "./wire"

/** Why a phrase has no text. closed: the server is away. */
export type HearingError = VoiceError | "closed"

export type Heard =
  | { type: "speech" }
  | { type: "words"; phrase: number; text: string }
  /** The final text; an empty one means that nothing was said. */
  | { type: "phrase"; phrase: number; text: string }
  | { type: "failed"; phrase: number; code: HearingError }
  | { type: "place"; place: Place }

export interface Ear {
  push(pcm: Int16Array): void
  /** The phrase is complete. */
  end(): void
  /** Forgets every phrase without a text. */
  cancel(): void
  /** Has the phrases that failed written down once more, from their first sample. */
  again(): void
  close(): void
}

export interface EarOptions {
  use: Use
  language?: string
  live: boolean
  /** Finds the phrases in the sound. Without it everything up to end is one. */
  cut?: { endMs: number; maxMs?: number }
  on: (e: Heard) => void
}

export interface Hearing {
  open(o: EarOptions): Ear
}

/** One phrase with its sound, which stays until its final text is there. */
export interface Phrase {
  readonly n: number
  readonly chunks: Int16Array[]
  samples: number
  ended: boolean
}

export type Answer =
  | { type: "words"; phrase: number; text: string }
  | { type: "text"; phrase: number; text: string }
  | { type: "failed"; phrase: number; code: HearingError }

/** What writes phrases down. It gets each from its first sample and reads what comes later from the phrase itself. */
export interface Engine {
  take(p: Phrase): void
  more(p: Phrase, pcm: Int16Array): void
  end(p: Phrase): void
  drop(p: Phrase): void
  close(): void
}

export interface Clock {
  now: () => number
  setTimeout: (f: () => void, ms: number) => unknown
  clearTimeout: (t: unknown) => void
}

export const realClock: Clock = {
  now: () => performance.now(),
  setTimeout: (f, ms) => setTimeout(f, ms),
  clearTimeout: (t) => clearTimeout(t as ReturnType<typeof setTimeout>),
}
