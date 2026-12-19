export type Politeness = "polite" | "assertive"

export interface Spoken {
  id: number
  text: string
  politeness: Politeness
}

type Listener = (s: Spoken) => void

const MAX_TEXT = 500
const MAX_REMEMBERED = 50

export class Announcer {
  private readonly last = new Map<string, number>()
  private readonly listeners = new Set<Listener>()
  private seq = 0
  private readonly now: () => number
  private readonly gap: number

  constructor(now: () => number, gap = 2000) {
    this.now = now
    this.gap = gap
  }

  say(raw: string, politeness: Politeness = "polite"): boolean {
    const text = raw.replace(/\s+/g, " ").trim().slice(0, MAX_TEXT)
    if (!text) return false
    const at = this.now()
    const before = this.last.get(text)
    if (before !== undefined && at - before < this.gap) return false
    this.last.delete(text)
    this.last.set(text, at)
    if (this.last.size > MAX_REMEMBERED) {
      const oldest = this.last.keys().next().value
      if (oldest !== undefined) this.last.delete(oldest)
    }
    const spoken = { id: ++this.seq, text, politeness }
    for (const l of this.listeners) l(spoken)
    return true
  }

  subscribe(l: Listener): () => void {
    this.listeners.add(l)
    return () => {
      this.listeners.delete(l)
    }
  }
}

export const announcer = new Announcer(() => Date.now())

export function announce(text: string, politeness: Politeness = "polite"): void {
  announcer.say(text, politeness)
}
