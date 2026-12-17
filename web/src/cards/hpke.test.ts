import { expect, test } from "bun:test"
import { canSeal, fromBase64Url, schedule, seal, toBase64Url } from "./hpke"
import { pairOf } from "./hpke-testkit"

const hex = (s: string) => Uint8Array.fromHex(s)

// RFC 9180, appendix A.3.1: DHKEM(P-256, HKDF-SHA256), HKDF-SHA256, AES-128-GCM, base mode.
const rfc = {
  info: hex("4f6465206f6e2061204772656369616e2055726e"),
  skEm: hex("4995788ef4b9d6132b249ce59a77281493eb39af373d236a1fe415cb0c2d7beb"),
  enc: hex(
    "04a92719c6195d5085104f469a8b9814d5838ff72b60501e2c4466e5e67b325ac98536d7b61a1af4b78e5b7f951c0900be863c403ce65c9bfcb9382657222d18c4",
  ),
  pkRm: hex(
    "04fe8c19ce0905191ebc298a9245792531f26f0cece2460639e8bc39cb7f706a826a779b4cf969b8a0e539c7f62fb3d30ad6aa8f80e30f1d128aafd68a2ce72ea0",
  ),
  shared: "c0d26aeab536609a572b07695d933b589dcf363ff9d93c93adea537aeabb8cb8",
  key: "868c066ef58aae6dc589b6cfdd18f97e",
  nonce: "4e0bc5018beba4bf004cca59",
  aad: hex("436f756e742d30"),
  pt: hex("4265617574792069732074727574682c20747275746820626561757479"),
  ct: "5ad590bb8baa577f8619db35a36311226a896e7342a6d836d8b7bcd2f20b6c7f9076ac232e3ab2523f39513434",
}

test("the key schedule and the first message match RFC 9180", async () => {
  const s = await schedule(rfc.pkRm, rfc.info, await pairOf(rfc.skEm, rfc.enc))
  expect(s.enc).toEqual(rfc.enc)
  expect(s.shared.toHex()).toBe(rfc.shared)
  expect(s.key.toHex()).toBe(rfc.key)
  expect(s.nonce.toHex()).toBe(rfc.nonce)
  const key = await crypto.subtle.importKey("raw", s.key, "AES-GCM", false, ["encrypt"])
  const ct = await crypto.subtle.encrypt({ name: "AES-GCM", iv: s.nonce, additionalData: rfc.aad }, key, rfc.pt)
  expect(new Uint8Array(ct).toHex()).toBe(rfc.ct)
})

test("every message has a key of its own", async () => {
  const [a, b] = await Promise.all([seal(rfc.pkRm, rfc.info, rfc.pt), seal(rfc.pkRm, rfc.info, rfc.pt)])
  expect(a.enc).not.toEqual(b.enc)
  expect(a.ciphertext).not.toEqual(b.ciphertext)
  expect(a.ciphertext.length).toBe(rfc.pt.length + 16)
})

test("a key that is not a point of the curve is refused", () => {
  const off = rfc.pkRm.slice()
  off[64] = (off[64] ?? 0) ^ 1
  for (const key of [off, rfc.pkRm.slice(0, 64), new Uint8Array(65), new Uint8Array()])
    expect(seal(key, rfc.info, rfc.pt)).rejects.toThrow()
})

test("base64url goes both ways and refuses anything else", () => {
  for (const n of [0, 1, 2, 3, 65]) {
    const b = crypto.getRandomValues(new Uint8Array(n))
    expect(toBase64Url(b)).not.toMatch(/[+/=]/)
    expect(fromBase64Url(toBase64Url(b))).toEqual(b)
  }
  for (const s of ["a+b/", "ab==", "a b", "é"]) expect(() => fromBase64Url(s)).toThrow()
})

test("without WebCrypto nothing can be sealed", () => {
  expect(canSeal()).toBe(true)
  expect(canSeal({})).toBe(false)
  expect(canSeal({ crypto: {} })).toBe(false)
  expect(canSeal({ crypto: { subtle: undefined } })).toBe(false)
  // oxlint-disable-next-line unicorn/no-null
  expect(canSeal({ crypto: { subtle: null } })).toBe(false)
})
