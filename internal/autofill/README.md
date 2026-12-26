# autofill

The server half of the device autofill protocol (`device/docs/PROTOCOL.md`, gap D5). The device's AutofillService
reports a focused fillable field; this engine matches the Stash entries bound to that app or site and offers their
labels, and when the user picks one it answers with the secret to fill. Without this engine the device's
`autofill.query` and `autofill.get` requests go unanswered and time out after 120 s.

Scope: this is step 7c, matching and the app-cert binding only. Saving a new login (D-6) and the
agent-fill path (D-7) are not here.

## What it does

- Answers `autofill.query` by matching the logins in Stash and calling `autofill.offer`
  with each match's id, label and username. The offer carries no secret value.
- Answers `autofill.get` (the user picked an entry) by resolving the picked entry and calling `autofill.respond` with
  what the form has fields for and nothing else: the user name, the password, the one-time code. What a field is for is the
  phone's `hint`; one without a hint, such as a password field that is not shown yet, asks for nothing.
- Notes what became of the login on `autofill.done`, the phone's word about the same `requestId`. Until then it is noted as
  sent, and stays so when no word comes; only a login that was filled in counts as used. When the owner picked a login and the
  phone could not fill it, `Options.Unfilled` tells them what to do, at most once an hour for a login and app.
- Drops a pending request on `autofill.cancel`, on its TTL, or on `fleet.reconnected`.

## Matching

Every identity it matches on — the package, the device-computed signing certificates (`signers`) and the `webDomain` —
comes only from the device event (SEC-8). Field hints, types and typed-in text are untrusted display data and never
steer a match.

- **App match.** The device package equals a binding's package (and, when the binding is scoped to an Android profile,
  the profile too) **and** the binding's stored certificate is among the query's `signers`. A binding with no
  certificate yet matches on the package alone, once: its certificate is remembered on the first confirmed fill
  (trust on first use) and bound thereafter, so a repackaged app that shares the name but not the certificate gets
  nothing. A query with no signers matches no app binding.
- **Site match.** Only for a trusted-for-site caller, i.e. one whose `webDomain` the device left in place because it
  verified the caller is the trusted Popcan Chromium. `webDomain` is honoured only as an **https** URL; an http or
  schemeless one yields no host and so no site match. A record matches when a stored site equals the host or shares its
  registrable domain (Public Suffix List, `golang.org/x/net/publicsuffix`).
- A record with only a web binding is unbound for an app-only (no-`webDomain`) caller and is never offered.

## While an agent uses the phone

`Options.Driving` names everyone but the owner who may have a hand on the app: agents, skills, tasks and clients that hold
a display it is on, or used one a moment ago. While there is one, only logins that all of them may use are
offered, and the same is asked again when one is picked, for those of both moments. "Ask me every time" is not open: nobody
is asked here, `credentials_request` does that. An app whose certificate is not known yet needs the owner's own tap. The
fill is recorded under who used the phone, and `Options.Hide` gets every value before it goes out, so that screens,
pictures and records of agents hide it, whoever filled it.

## A phone on another machine

Whoever controls the phone's machine can name one app and site after another and pick every login that is offered. So
`Options.Machine` is asked before a login leaves: `internal/machines/service` lets one go only after the owner said yes to it
for that app or site, asks the first time, and stops all of them when more than 5 different ones were wanted within an hour.
Then nothing is offered either. What was sent is noted apart from what the phone says it filled: the phone's word is not
proof, and a password it got is known there either way. The fill stands in the history with the machine's name. The app or site in question is the one
the login is bound to, so a device cannot make up new ones. Names of logins and usernames in an offer are not held back. On the
machine Popcan runs on nothing is asked and nothing is noted.

## Guarantees

- **Identity is the device's.** `package`, `signers` and `webDomain` are read only from the decoded event; nothing an
  app or agent sets is ever read for a security decision.
- **"Same app" is package and certificate.** Everywhere it matters, an app is the package together with a signing
  certificate among the device's `signers`; a certificate once bound is never silently rebound.
- **No secret leaves except in the fill.** The offer and the engine's pending state hold ids, labels and usernames
  only. A value is read from Stash and placed only in the single `autofill.respond` call for the picked entry. No
  secret or field text is logged, traced or put into an error (SEC-3).
- **Bounded and replay-safe.** Pending requests are keyed by `requestId`, capped at `maxPending` and expire after the
  TTL (MOD-13); a `requestId` already pending or lately answered is refused, and a get for an entry that was never
  offered is refused without a value.

Everything a device sends is decoded in `internal/deviceapi` (SEC-2); this package only drives the typed client and the
Stash.
