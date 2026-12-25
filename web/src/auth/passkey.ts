import { passkeySignInBegin, passkeySignInFinish } from "../api/api.gen"
import { getPasskey } from "../lib/webauthn"

/** Asks the browser for a passkey and signs in with it, also to confirm a sign-in that is a while old. */
export async function signInWithPasskey(): Promise<void> {
  const b = await passkeySignInBegin()
  await passkeySignInFinish({ ceremony: b.ceremony, response: await getPasskey(b.options) })
}
