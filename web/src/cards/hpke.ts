// RFC 9180 base mode, sender side only: DHKEM(P-256, HKDF-SHA256), HKDF-SHA256, AES-128-GCM.
const HASH = 32
const KEY = 16
const NONCE = 12
const POINT = 65
const KEM = [0x4b, 0x45, 0x4d, 0x00, 0x10]
const SUITE = [0x48, 0x50, 0x4b, 0x45, 0x00, 0x10, 0x00, 0x01, 0x00, 0x01]
const VERSION = "HPKE-v1"
const CURVE = { name: "ECDH", namedCurve: "P-256" } as const

type Bytes = Uint8Array<ArrayBuffer>

const none: Bytes = new Uint8Array()
const utf8 = (s: string): Bytes => new TextEncoder().encode(s)

export function concat(...parts: (Bytes | readonly number[])[]): Bytes {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0))
  let at = 0
  for (const p of parts) {
    out.set(p, at)
    at += p.length
  }
  return out
}

async function hmac(key: Bytes, data: Bytes): Promise<Bytes> {
  const k = await crypto.subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, ["sign"])
  return new Uint8Array(await crypto.subtle.sign("HMAC", k, data))
}

// An empty salt is HashLen zeros (RFC 5869); WebCrypto refuses an empty HMAC key.
const extract = (suite: readonly number[], salt: Bytes, label: string, ikm: Bytes) =>
  hmac(salt.length > 0 ? salt : new Uint8Array(HASH), concat(utf8(VERSION), suite, utf8(label), ikm))

// One block is enough: nothing here is longer than the hash.
async function expand(suite: readonly number[], prk: Bytes, label: string, info: Bytes, length: number) {
  const block = await hmac(prk, concat([length >> 8, length & 0xff], utf8(VERSION), suite, utf8(label), info, [1]))
  return block.slice(0, length)
}

export interface SealedMessage {
  enc: Bytes
  ciphertext: Bytes
}

export interface Schedule {
  enc: Bytes
  shared: Bytes
  key: Bytes
  nonce: Bytes
}

export async function schedule(recipient: Bytes, info: Bytes, ephemeral?: CryptoKeyPair): Promise<Schedule> {
  if (recipient.length !== POINT) throw new Error("not a P-256 key")
  const { subtle } = crypto
  const pk = await subtle.importKey("raw", recipient, CURVE, false, [])
  const pair = ephemeral ?? (await subtle.generateKey(CURVE, false, ["deriveBits"]))
  const enc = new Uint8Array(await subtle.exportKey("raw", pair.publicKey))
  const dh = new Uint8Array(await subtle.deriveBits({ name: "ECDH", public: pk }, pair.privateKey, 256))
  const prk = await extract(KEM, none, "eae_prk", dh)
  const shared = await expand(KEM, prk, "shared_secret", concat(enc, recipient), HASH)
  const context = concat(
    [0],
    await extract(SUITE, none, "psk_id_hash", none),
    await extract(SUITE, none, "info_hash", info),
  )
  const secret = await extract(SUITE, shared, "secret", none)
  return {
    enc,
    shared,
    key: await expand(SUITE, secret, "key", context, KEY),
    nonce: await expand(SUITE, secret, "base_nonce", context, NONCE),
  }
}

export async function seal(
  recipient: Bytes,
  info: Bytes,
  plaintext: Bytes,
  ephemeral?: CryptoKeyPair,
): Promise<SealedMessage> {
  const s = await schedule(recipient, info, ephemeral)
  const key = await crypto.subtle.importKey("raw", s.key, "AES-GCM", false, ["encrypt"])
  const sealed = await crypto.subtle.encrypt({ name: "AES-GCM", iv: s.nonce }, key, plaintext)
  return { enc: s.enc, ciphertext: new Uint8Array(sealed) }
}

/** False outside secure contexts and in hosts that take WebCrypto away. */
export function canSeal(scope: { crypto?: { subtle?: unknown } } = globalThis): boolean {
  return typeof scope.crypto?.subtle === "object" && scope.crypto.subtle !== null
}

export function toBase64Url(b: Bytes): string {
  let s = ""
  for (const x of b) s += String.fromCharCode(x)
  return btoa(s).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "")
}

export function fromBase64Url(s: string): Bytes {
  if (!/^[A-Za-z0-9_-]*$/.test(s)) throw new Error("not base64url")
  const bin = atob(s.replaceAll("-", "+").replaceAll("_", "/"))
  return Uint8Array.from(bin, (c) => c.charCodeAt(0))
}
