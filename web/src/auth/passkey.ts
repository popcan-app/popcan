import { passkeySignInBegin, passkeySignInFinish, signOut } from "../api/api.gen"
import { getPasskey } from "../lib/webauthn"

/** Lets go of a question at once, also where a password manager in its place does not hear the signal. */
function untilAborted<T>(asked: Promise<T>, signal: AbortSignal | undefined): Promise<T> {
  if (!signal) return asked
  return new Promise((resolve, reject) => {
    signal.addEventListener("abort", () => reject(signal.reason), { once: true })
    asked.then(resolve, reject)
  })
}

/**
 * Asks the browser for a passkey and signs in with it, also to confirm a sign-in that is a while old. A signal closes
 * the browser's question, and nothing is sent after it.
 */
export async function signInWithPasskey(signal?: AbortSignal): Promise<void> {
  const b = await passkeySignInBegin({ signal })
  const response = await untilAborted(getPasskey(b.options, signal), signal)
  signal?.throwIfAborted()
  await passkeySignInFinish({ ceremony: b.ceremony, response })
}

let undoing: Promise<unknown> = Promise.resolve()

/** Why a sign-in stops when its page went away: the question is closed, but what the server already took stays. */
export const LEFT = new DOMException("The page of the sign-in went away", "AbortError")

/** Signs in with a passkey unless it is cancelled. A cancel that comes too late for the server signs out again. */
export function passkeyUnlessCancelled(signal: AbortSignal): Promise<void> {
  const run = signInWithPasskey(signal).then(async () => {
    if (!signal.aborted || signal.reason === LEFT) return
    await signOut()
    signal.throwIfAborted()
  })
  signal.addEventListener("abort", () => (undoing = run.catch(() => undefined)), { once: true })
  return run
}

/** Waits until a cancelled sign-in is undone, so that it cannot end the one that comes after it. */
export const cancelledIsUndone = (): Promise<unknown> => undoing
