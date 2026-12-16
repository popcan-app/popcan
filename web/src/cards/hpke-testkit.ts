import { toBase64Url } from "./hpke"

type Bytes = Uint8Array<ArrayBuffer>

export async function pairOf(secret: Bytes, point: Bytes): Promise<CryptoKeyPair> {
  const curve = { name: "ECDH", namedCurve: "P-256" }
  const [x, y] = [toBase64Url(point.slice(1, 33)), toBase64Url(point.slice(33))]
  const jwk = { kty: "EC", crv: "P-256", x, y, ext: true }
  return {
    publicKey: await crypto.subtle.importKey("jwk", jwk, curve, true, []),
    privateKey: await crypto.subtle.importKey("jwk", { ...jwk, d: toBase64Url(secret) }, curve, false, ["deriveBits"]),
  }
}
