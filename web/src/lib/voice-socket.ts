export const LISTEN_PATH = "/api/v1/voice/listen"

export type VoiceError = "unset" | "cloud" | "refused" | "timeout" | "busy" | "failed" | "bad_input"

export type VoiceMessage =
  | { type: "ready"; rate: number; endOfSpeechMs: number }
  | { type: "speech" }
  | { type: "heard"; id: number }
  | { type: "transcript"; id: number; text: string }
  | { type: "nothing"; id: number }
  | { type: "error"; id?: number; code: VoiceError }

const ERRORS = new Set<string>(["unset", "cloud", "refused", "timeout", "busy", "failed", "bad_input"])

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}

const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : undefined)

/** The server's message about the microphone, or null for anything else. */
export function parseVoiceMessage(raw: string): VoiceMessage | null {
  let v: unknown
  try {
    v = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isRecord(v)) return null
  const id = num(v.id)
  switch (v.type) {
    case "ready": {
      const rate = num(v.rate)
      return rate ? { type: "ready", rate, endOfSpeechMs: num(v.endOfSpeechMs) ?? 0 } : null
    }
    case "speech":
      return { type: "speech" }
    case "heard":
    case "nothing":
      return id === undefined ? null : { type: v.type, id }
    case "transcript":
      return id === undefined || typeof v.text !== "string" ? null : { type: "transcript", id, text: v.text }
    case "error": {
      const code = typeof v.code === "string" && ERRORS.has(v.code) ? (v.code as VoiceError) : "failed"
      return id === undefined ? { type: "error", code } : { type: "error", id, code }
    }
  }
  return null
}

export type MicrophoneEnd = "denied" | "insecure" | "unsupported" | "busy" | "failed" | "closed" | "stopped"

/** Why the server closed the phone's microphone, from its error notice. */
export function microphoneEnd(data: unknown): MicrophoneEnd | undefined {
  if (typeof data !== "string") return undefined
  try {
    const v = JSON.parse(data) as { type?: unknown; code?: unknown }
    if (v.type !== "error") return undefined
    if (v.code === "unsupported" || v.code === "busy") return v.code
    return "failed"
  } catch {
    return undefined
  }
}
