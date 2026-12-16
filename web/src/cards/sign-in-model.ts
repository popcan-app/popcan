import { isRecord } from "./card-props"
import { concat, fromBase64Url, seal, toBase64Url } from "./hpke"

export type FieldKind = "login" | "password" | "code" | "secret"
export type SignInStatus = "pending" | "answered" | "denied" | "expired" | "waiting for the owner"

export interface SignInFieldView {
  name: string
  kind: FieldKind
}

export interface SignInAsked {
  id: string
  status: SignInStatus
  label: string
  package: string
  site: string
  who: string
  reason: string
  fields: readonly SignInFieldView[]
  changed: boolean
  /** Unix seconds. */
  expiresAt: number
}

export interface SignInCardData extends SignInAsked {
  publicKey: string
  link: string
}

export interface SealedAnswer {
  enc: string
  ciphertext: string
}

const META = "app.popcan/signin"
const PURPOSE = "popcan sign-in v1"
const PAD = 512
const MAX_FIELDS = 8
const KINDS: readonly FieldKind[] = ["login", "password", "code", "secret"]
const STATUSES: readonly SignInStatus[] = ["pending", "answered", "denied", "expired", "waiting for the owner"]

const text = (v: unknown, max: number) => (typeof v === "string" && v.length <= max ? v : "")

export function webLink(raw: unknown): string {
  if (typeof raw !== "string" || raw.length > 2048) return ""
  try {
    const u = new URL(raw)
    return (u.protocol === "https:" || u.protocol === "http:") && !u.username && !u.password ? u.href : ""
  } catch {
    return ""
  }
}

export function readSignIn(raw: unknown): SignInCardData | undefined {
  if (!isRecord(raw) || !Array.isArray(raw.fields) || raw.fields.length > MAX_FIELDS) return undefined
  const fields: SignInFieldView[] = []
  for (const f of raw.fields as unknown[]) {
    if (!isRecord(f)) return undefined
    const name = text(f.name, 60)
    const kind = KINDS.find((k) => k === f.kind)
    if (!name || !kind || fields.some((x) => x.name === name)) return undefined
    fields.push({ name, kind })
  }
  const id = text(raw.id, 64)
  const status = STATUSES.find((s) => s === raw.status)
  const site = text(raw.site, 2048)
  const pkg = text(raw.package, 300)
  if (!id || !status || !(site || pkg)) return undefined
  return {
    id,
    status,
    fields,
    site,
    package: pkg,
    label: text(raw.label, 300),
    who: text(raw.who, 300),
    reason: text(raw.reason, 2000),
    changed: raw.changed === true,
    expiresAt: typeof raw.expiresAt === "number" ? raw.expiresAt : 0,
    publicKey: text(raw.publicKey, 200),
    link: webLink(raw.link),
  }
}

/** The card's right to answer. It travels beside the answer, where a client's model does not read it. */
export function answerCode(meta: Readonly<Record<string, unknown>> | undefined): string {
  const m = meta?.[META]
  return isRecord(m) ? text(m.code, 64) : ""
}

export function sealInfo(r: Pick<SignInAsked, "id" | "package" | "site" | "fields">) {
  const enc = new TextEncoder()
  return concat(
    ...[PURPOSE, r.id, r.package, r.site, ...r.fields.map((f) => f.name)].flatMap((part) => {
      const b = enc.encode(part)
      return [[(b.length >>> 24) & 0xff, (b.length >>> 16) & 0xff, (b.length >>> 8) & 0xff, b.length & 0xff], b]
    }),
  )
}

/** Padded, so the length of what travels says nothing about the password. */
export function padded(values: Readonly<Record<string, string>>) {
  const b = new TextEncoder().encode(JSON.stringify(values))
  const out = new Uint8Array(Math.ceil((b.length + 1) / PAD) * PAD).fill(0x20)
  out.set(b)
  return out
}

export async function sealAnswer(
  r: Pick<SignInCardData, "id" | "package" | "site" | "fields" | "publicKey">,
  values: Readonly<Record<string, string>>,
  ephemeral?: CryptoKeyPair,
): Promise<SealedAnswer> {
  const { enc, ciphertext } = await seal(fromBase64Url(r.publicKey), sealInfo(r), padded(values), ephemeral)
  return { enc: toBase64Url(enc), ciphertext: toBase64Url(ciphertext) }
}

export function isOpen(status: SignInStatus): boolean {
  return status === "pending" || status === "waiting for the owner"
}
