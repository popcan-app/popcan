# siptest

A fake SIP provider for tests, on loopback only: the far side of `voicetest.Run` for `sipua`, and the provider the calls service talks to in its end-to-end tests. It shares no code with `sipua` on purpose, so a bug in the phone's SDP, RTP or digest code cannot hide behind the same bug on the far side.

## API

- `New(t, Options)` listens on `127.0.0.1` over UDP, TCP and TLS and closes everything at the end of the test. `Options.Challenge` makes it answer the phone's INVITEs with 407 first; `ClientTLS` is what it trusts when it dials TLS itself; `Certificate` replaces its own self-signed certificate (give two providers the same one to let them call each other over TLS); `OneContact` keeps one contact for the account and answers any other with that code until the first is taken back, also after `Drop()`; `ID` is the account id `SecureConfig` uses (`ID`, `"far"`, by default).
- `Account(id, secure)` is a `voice.Account` for it: UDP, or TLS with `Secure` set. `RootCAs()` is the pool the phone needs to trust it; `Cert(t)` makes a fresh certificate and pool.
- `HomeAccount(id)` is an account as a box in a home network gives it: over TCP, without encryption and without a domain. `Drop()` closes its connections too.
- Registrar: digest (`User`, `Password`, realm `Domain`) with `qop=auth`; an unknown nonce gets a `stale=true` challenge, wrong credentials 403, the user name `Nobody` 404. `Bindings()`, `Registers()` and `Token()` (the registered Contact user) report what it saw; `Grant(seconds)` overrides the expiry it grants; `Bind(user)` puts the contact of another phone in place of all others.
- `Call(ctx, voicetest.Call)` sends an INVITE to the registered contact, offering PCMA, PCMU and telephone-event 96, with SRTP (SDES) when the contact registered over TLS and `Call.Plain` is false.
- `NextDial(ctx)` returns the next INVITE the phone sent; the returned `Inbound` rings, answers (echoing the offer's first codec and telephone-event type) or rejects with any code. `AnswerPlain(true)` answers without crypto even when offered.
- `Register(ctx, Registration)` registers with another provider's registrar, or replays a given `Authorization` value.
- Legs carry 160-byte frames, RFC 4733 digits (each event once, by RTP timestamp) and BYE both ways.
- `Stranger`, `Replay`, `Malformed` and `Oversized` send hostile INVITEs to the registered contact over UDP.

## Limits

Frames other than 160 bytes are ignored; at most 64 frames wait for the reader and 64 dials wait in `NextDial` (more get 486). An unanswered dial is given up after 30 s with 480.
