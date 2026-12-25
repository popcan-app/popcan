# passkeys

The server half of the device passkeys protocol (`device/docs/PROTOCOL.md`, gap D6#6). The device is the credential
provider; Popcan is the authenticator that keeps the keys and signs. Without this engine the device's `passkey.create`
and `passkey.get` requests go unanswered and time out after 120 s.

## What it does

- Offers the device the metadata of the credentials in Stash (`passkeys.sync`) when the connection comes up, when it
  reconnects (`fleet.reconnected`), after the engine registers a new credential, on a slow safety ticker, and whenever
  the owner removes one in the panel (`vault.OnPasskeyChange` → `Kick`). The sync carries no private key.
- Answers `passkey.create` by asking the owner, and where to save it when Stash has logins of the site (`PasskeyPlaces`,
  DECISIONS 302): the only login that fits comes first, otherwise a new one. An answer that is none of the choices creates
  nothing. Then Stash generates an ES256 key and the attestation goes back.
- Answers `passkey.get` by asking the owner, then having Stash sign the assertion and returning it.
- Cancels an in-flight request on `passkey.cancel`.
- Takes a new passkey back (`ForgetPasskey`) when the phone answers `nothing_pending`: the app went away before it got it.
  Any other failure keeps it, since the site may know it (DECISIONS 320).

- Tries every 5 seconds to listen again while it does not, so requests after a start of the phone are answered within
  the device's 120 s.

## Guarantees

- **Owner approval, always.** Every create and sign-in is an owner-only `asks` confirmation or question (`Caller.OnlyOwner`), so no
  automatic approval, standing grant or client chat ever answers for the owner. A request that is not allowed is refused
  with `not_allowed`; a cancelled or timed-out one with `cancelled`.
- **A question ends with its request.** When the phone cancels it or the time is over, it is withdrawn from the Inbox.
- **The question names the app** by its package, as the system app gives it. The name an app shows is its own choice, so
  it is not used; a package that is not one is said to be unnamed.
- **A passkey keeps to its profile.** The sync names the Android users of a login that belongs to profiles only. A request
  for a passkey of another profile is refused without a question, and Stash checks the profile once more before it signs.
  The question names the profile (DECISIONS 320).
- **Replay defence.** A `requestId` already in flight or lately answered is dropped, so a captured request cannot be
  replayed into a second signature. At most `maxInflight` requests run at once (MOD-13).
- **The device decides the relying party.** The engine passes the request's `rpId` straight to Stash, which signs only a
  credential registered for that relying party; a request naming a foreign origin or an unknown credential is refused.
- **No secret leaves.** The private key, the signature and the client-data hash are never logged or traced; only codes,
  counts and ids are. The engine never sees the private key — Stash signs.

Everything a device sends is decoded in `internal/deviceapi` (SEC-2); this package only drives the typed client.
