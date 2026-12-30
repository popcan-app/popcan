import { wsUrl } from "../api/request"

export const SPEAK_PATH = "/api/v1/voice/speak"
const TRIES = 4
const RETRY_MS = 500
const AHEAD = 2

type FromServer =
  | { type: "sentence"; n: number; mime: string; language: string }
  | { type: "end" }
  | { type: "error"; code: string }

/** The server's message about what is read aloud, or null for anything else. */
export function parseSpoken(raw: string): FromServer | null {
  let v: unknown
  try {
    v = JSON.parse(raw)
  } catch {
    return null
  }
  if (typeof v !== "object" || v === null) return null
  const { type, n, mime, language, code } = v as Record<string, unknown>
  if (type === "end") return { type }
  if (type === "error") return { type, code: typeof code === "string" ? code : "failed" }
  if (type !== "sentence" || typeof n !== "number" || typeof mime !== "string" || !mime.startsWith("audio/"))
    return null
  return { type, n, mime, language: typeof language === "string" ? language : "" }
}

let current: Reading | undefined
const watchers = new Set<(on: boolean) => void>()

function tell() {
  for (const w of watchers) w(speaking())
}

export function speaking(): boolean {
  return current?.heard ?? false
}

export function watchSpeaking(w: (on: boolean) => void): () => void {
  watchers.add(w)
  return () => watchers.delete(w)
}

/**
 * One text read aloud. The server hides secrets, parts the text into sentences and sends them one by one, at most two that were
 * not played. A line that breaks is opened again for the next sentence, so nothing is heard twice.
 */
class Reading {
  /** Something of it was played. */
  heard = false
  readonly done: Promise<void>
  private readonly text: string
  private finish!: (error?: Error) => void
  private readonly audio = new Audio()
  private sock: WebSocket | undefined
  private timer: ReturnType<typeof setTimeout> | undefined
  private coming: { mime: string } | undefined
  private readonly queue: string[] = []
  private playing: string | undefined
  private next = 1
  private language = ""
  private tries = 0
  private over = false
  private error: Error | undefined

  constructor(text: string) {
    this.text = text
    this.done = new Promise((resolve, reject) => {
      this.finish = (error) => (error ? reject(error) : resolve())
    })
    this.audio.addEventListener("ended", this.played)
    this.audio.addEventListener("error", this.played)
    this.open()
  }

  stop(error?: Error) {
    this.over = true
    if (this.timer) clearTimeout(this.timer)
    const s = this.sock
    this.sock = undefined
    s?.close()
    this.audio.removeEventListener("ended", this.played)
    this.audio.removeEventListener("error", this.played)
    this.audio.pause()
    for (const url of this.queue.splice(0)) URL.revokeObjectURL(url)
    if (this.playing) URL.revokeObjectURL(this.playing)
    this.playing = undefined
    if (current === this) {
      current = undefined
      tell()
    }
    this.finish(error)
  }

  private waiting(): number {
    return this.queue.length + (this.playing ? 1 : 0)
  }

  private open() {
    this.timer = undefined
    const s = new WebSocket(wsUrl(SPEAK_PATH))
    s.binaryType = "arraybuffer"
    this.sock = s
    this.coming = undefined
    s.addEventListener("open", () => {
      const { text, next: from, language } = this
      s.send(JSON.stringify({ type: "start", text, from, waiting: this.waiting(), language }))
    })
    s.addEventListener("message", (ev: MessageEvent<unknown>) => {
      if (this.sock === s) this.take(ev.data)
    })
    s.addEventListener("close", () => {
      if (this.sock !== s) return
      this.sock = undefined
      this.again()
    })
  }

  /** Opens a broken line again once a sentence is wanted. */
  private again() {
    if (this.over || this.sock || this.timer || this.waiting() >= AHEAD) return
    if (this.tries >= TRIES) {
      this.end(new Error("voice: the line to the server is gone"))
      return
    }
    this.timer = setTimeout(() => this.open(), RETRY_MS * 2 ** this.tries++)
  }

  private take(data: unknown) {
    if (typeof data !== "string") {
      if (!this.coming || !(data instanceof ArrayBuffer)) return
      this.queue.push(URL.createObjectURL(new Blob([data], { type: this.coming.mime })))
      this.coming = undefined
      this.next++
      this.tries = 0
      this.play()
      return
    }
    const m = parseSpoken(data)
    if (m?.type === "sentence") {
      this.coming = { mime: m.mime }
      this.next = m.n
      this.language = m.language
    } else if (m) this.end(m.type === "error" ? new Error(`voice: ${m.code}`) : undefined)
  }

  /** No more sentences come; those that are here are still played. */
  private end(error?: Error) {
    this.over = true
    this.error = error
    const s = this.sock
    this.sock = undefined
    s?.close()
    if (this.waiting() === 0) this.stop(error)
  }

  private play() {
    if (this.playing) return
    const url = this.queue.shift()
    if (!url) {
      if (this.over) this.stop(this.error)
      return
    }
    this.playing = url
    this.audio.src = url
    if (!this.heard) {
      this.heard = true
      tell()
    }
    // A browser that lets nothing be heard now is left alone.
    this.audio.play().catch(() => {
      if (this.playing === url && this.audio.error === null) this.stop()
    })
  }

  private readonly played = () => {
    if (!this.playing) return
    URL.revokeObjectURL(this.playing)
    this.playing = undefined
    if (this.sock?.readyState === WebSocket.OPEN) this.sock.send(JSON.stringify({ type: "played" }))
    this.play()
    this.again()
  }
}

/** Stops what is being read aloud, and what was about to be: a new phrase of the owner always comes first. */
export function stopSpeaking() {
  current?.stop()
}

/** Reads text aloud through the server's role tts, after stopping whatever was read before. It ends when all was heard. */
export function speak(text: string): Promise<void> {
  stopSpeaking()
  if (!text.trim()) return Promise.resolve()
  current = new Reading(text)
  return current.done
}
