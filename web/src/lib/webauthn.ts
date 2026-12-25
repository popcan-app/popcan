type Json = Record<string, unknown>

function b64urlToBuf(s: string): ArrayBuffer {
  const pad = "=".repeat((4 - (s.length % 4)) % 4)
  const bin = atob((s + pad).replaceAll("-", "+").replaceAll("_", "/"))
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out.buffer
}

function bufToB64url(b: ArrayBuffer): string {
  const bytes = new Uint8Array(b)
  let bin = ""
  for (const x of bytes) bin += String.fromCharCode(x)
  return btoa(bin).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "")
}

export function passkeysAvailable(): boolean {
  return typeof window !== "undefined" && "PublicKeyCredential" in window && window.isSecureContext
}

function creds(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
  if (!Array.isArray(list)) return undefined
  return list.map((c: Json) => ({ ...c, id: b64urlToBuf(String(c.id)) }) as PublicKeyCredentialDescriptor)
}

export async function createPasskey(options: unknown): Promise<Json> {
  const pk = (options as { publicKey: Json }).publicKey
  const user = pk.user as Json
  const publicKey = {
    ...pk,
    challenge: b64urlToBuf(String(pk.challenge)),
    user: { ...user, id: b64urlToBuf(String(user.id)) },
    excludeCredentials: creds(pk.excludeCredentials),
  } as unknown as PublicKeyCredentialCreationOptions
  const cred = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential
  const r = cred.response as AuthenticatorAttestationResponse
  return {
    id: cred.id,
    rawId: bufToB64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bufToB64url(r.clientDataJSON),
      attestationObject: bufToB64url(r.attestationObject),
      transports: r.getTransports(),
    },
  }
}

export async function getPasskey(options: unknown, signal?: AbortSignal): Promise<Json> {
  const pk = (options as { publicKey: Json }).publicKey
  const publicKey = {
    ...pk,
    challenge: b64urlToBuf(String(pk.challenge)),
    allowCredentials: creds(pk.allowCredentials),
  } as unknown as PublicKeyCredentialRequestOptions
  const cred = (await navigator.credentials.get({ publicKey, signal })) as PublicKeyCredential
  const r = cred.response as AuthenticatorAssertionResponse
  return {
    id: cred.id,
    rawId: bufToB64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: bufToB64url(r.clientDataJSON),
      authenticatorData: bufToB64url(r.authenticatorData),
      signature: bufToB64url(r.signature),
      userHandle: r.userHandle ? bufToB64url(r.userHandle) : null,
    },
  }
}

export const testing = { b64urlToBuf, bufToB64url }

/** Whether the owner closed the browser's own dialog, which is no failure to report. */
export function dismissed(e: unknown): boolean {
  return e instanceof DOMException && (e.name === "NotAllowedError" || e.name === "AbortError")
}

export async function unlessDismissed(run: () => Promise<unknown>): Promise<void> {
  try {
    await run()
  } catch (e) {
    if (!dismissed(e)) throw e
  }
}
