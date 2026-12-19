import { ApiError } from "../api/request"

const MAX_SPOKEN = 1500

let current: { audio: HTMLAudioElement; url: string } | undefined
let pending: AbortController | undefined
const watchers = new Set<(on: boolean) => void>()

function tell() {
  for (const w of watchers) w(current !== undefined)
}

export function speaking(): boolean {
  return current !== undefined
}

export function watchSpeaking(w: (on: boolean) => void): () => void {
  watchers.add(w)
  return () => watchers.delete(w)
}

/** Stops what is being read aloud, and what was about to be: a new phrase of the owner always comes first. */
export function stopSpeaking() {
  pending?.abort()
  pending = undefined
  if (!current) return
  current.audio.pause()
  URL.revokeObjectURL(current.url)
  current = undefined
  tell()
}

/** The words of a reply worth reading aloud: no code, no link addresses, no Markdown marks, and not too many. */
export function spokenText(markdown: string): string {
  let s = markdown
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/`([^`]*)`/g, "$1")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/https?:\/\/\S+/g, " ")
    .replace(/^\s{0,3}(#{1,6}|>|[-*+]|\d+[.)])\s+/gm, "")
    .replace(/[*_~|]+/g, "")
    .replace(/\s+/g, " ")
    .trim()
  if (s.length > MAX_SPOKEN) {
    const cut = s.slice(0, MAX_SPOKEN)
    const end = Math.max(cut.lastIndexOf(". "), cut.lastIndexOf("! "), cut.lastIndexOf("? "))
    s = end > MAX_SPOKEN / 2 ? cut.slice(0, end + 1) : cut
  }
  return s
}

/** Reads text aloud through the server's role tts, after stopping whatever was read before. */
export async function speak(text: string): Promise<void> {
  stopSpeaking()
  const words = spokenText(text)
  if (!words) return
  const abort = new AbortController()
  pending = abort
  const res = await fetch("/api/v1/voice/speak", {
    method: "POST",
    headers: { "X-Popcan": "1", "Content-Type": "application/json" },
    body: JSON.stringify({ text: words }),
    credentials: "same-origin",
    signal: abort.signal,
  })
  if (!res.ok) throw new ApiError(res.status, res.statusText, [], null)
  const blob = await res.blob()
  if (abort.signal.aborted) return
  pending = undefined
  const url = URL.createObjectURL(blob)
  const audio = new Audio(url)
  current = { audio, url }
  tell()
  const done = () => {
    if (current?.audio !== audio) return
    URL.revokeObjectURL(url)
    current = undefined
    tell()
  }
  audio.addEventListener("ended", done)
  audio.addEventListener("error", done)
  await audio.play().catch(done)
}
