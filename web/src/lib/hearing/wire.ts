import {
  codes,
  kinds,
  MAX_TEXT,
  needs,
  reasons,
  uses,
  type Asset,
  type Code,
  type DeviceMessage,
  type Language,
  type Model,
  type Offer,
  type Permit,
  type Program,
  type ServerMessage,
} from "./speech.gen"

export * from "./speech.gen"

const MAX_OFFER = 256 << 10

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

function flag(v: unknown): boolean {
  if (typeof v !== "boolean") throw new Malformed()
  return v
}

function list<T>(v: unknown, item: (v: unknown) => T): T[] {
  if (!Array.isArray(v)) throw new Malformed()
  return v.map(item)
}

const known = <T extends string>(all: readonly T[], v: unknown): v is T => (all as readonly unknown[]).includes(v)

export const sent = (m: DeviceMessage): string => JSON.stringify(m)

/** A message of the listening connection, or nothing for one this page cannot use. */
export function readListening(raw: string): ServerMessage | undefined {
  try {
    const o = fields(JSON.parse(raw))
    switch (o["type"]) {
      case "ready":
        return o["rate"] === 16000 ? { type: "ready", rate: 16000, endOfSpeechMs: whole(o["endOfSpeechMs"]) } : undefined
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

const SHA = /^[0-9a-f]{64}$/

function asset(v: unknown): Asset {
  const o = fields(v)
  const sha256 = text(o["sha256"], 64)
  if (!SHA.test(sha256)) throw new Malformed()
  return { file: text(o["file"], 200), bytes: whole(o["bytes"]), sha256 }
}

function permit(v: unknown): Permit {
  const o = fields(v)
  if (flag(o["device"])) return { device: true }
  return { device: false, reason: known(reasons, o["reason"]) ? o["reason"] : "other" }
}

function program(v: unknown): Program[] {
  const o = fields(v)
  const all = list(o["needs"], (n) => n)
  const met = all.filter((n) => known(needs, n))
  return met.length === all.length ? [{ ...asset(v), needs: met }] : []
}

function language(v: unknown): Language {
  const o = fields(v)
  return { code: text(o["code"], 32), codes: list(o["codes"], (c) => text(c, 64)) }
}

function model(v: unknown): Model[] {
  const o = fields(v)
  const kind = o["kind"]
  if (!known(kinds, kind)) return []
  const m: Model = { name: text(o["name"], 200), kind, files: list(o["files"], asset) }
  if (kind !== "recognizer") return [m]
  const clip = fields(o["clip"])
  return [
    {
      ...m,
      languages: list(o["languages"], language),
      clip: { ...asset(clip), language: text(clip["language"], 64), text: text(clip["text"], 2 * MAX_TEXT) },
    },
  ]
}

/** What the server leaves to this device, or nothing when it makes no sense. */
export function readOffer(raw: string): Offer | undefined {
  if (raw.length > MAX_OFFER) return undefined
  try {
    const o = fields(JSON.parse(raw))
    const all = fields(o["uses"])
    const [chat, call, phone] = uses.map((u) => permit(all[u])) as [Permit, Permit, Permit]
    return {
      here: flag(o["here"]),
      live: flag(o["live"]),
      uses: { chat, call, phone },
      programs: list(o["programs"], program).flat(),
      models: list(o["models"], model).flat(),
    }
  } catch {
    return undefined
  }
}
