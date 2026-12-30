import { codes, MAX_TEXT, type Code, type DeviceMessage, type ServerMessage } from "./speech.gen"

export * from "./speech.gen"

type Fields = Record<string, unknown>

class Malformed extends Error {}

function fields(v: unknown): Fields {
  if (typeof v !== "object" || v === null || Array.isArray(v)) throw new Malformed()
  return v as Fields
}

function text(v: unknown, max: number): string {
  if (typeof v !== "string" || v === "" || v.length > max) throw new Malformed()
  return v
}

function whole(v: unknown): number {
  if (!Number.isSafeInteger(v) || (v as number) <= 0) throw new Malformed()
  return v as number
}

const known = <T extends string>(all: readonly T[], v: unknown): v is T => (all as readonly unknown[]).includes(v)

export const sent = (m: DeviceMessage): string => JSON.stringify(m)

/** A message of the listening connection, or nothing for one this page cannot use. */
export function readListening(raw: string): ServerMessage | undefined {
  try {
    const o = fields(JSON.parse(raw))
    switch (o["type"]) {
      case "ready":
        return o["rate"] === 16000
          ? { type: "ready", rate: 16000, endOfSpeechMs: whole(o["endOfSpeechMs"]) }
          : undefined
      case "heard":
      case "nothing":
        return { type: o["type"], phrase: whole(o["phrase"]) }
      case "partial":
      case "transcript":
        return { type: o["type"], phrase: whole(o["phrase"]), text: text(o["text"], 2 * MAX_TEXT) }
      case "error": {
        const code: Code = known(codes, o["code"]) ? o["code"] : "failed"
        return o["phrase"] === undefined ? { type: "error", code } : { type: "error", code, phrase: whole(o["phrase"]) }
      }
    }
  } catch {
    return undefined
  }
  return undefined
}
