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
