# voicetest

The conformance suite of `internal/voice`. `Run(t, factory)` calls `factory` once per subtest, in parallel, and checks the contract against an in-process far side on loopback.

## Env

`factory(t)` returns an `Env`:

- `Phone`: a fresh implementation, closed by the factory's cleanup.
- `Far`: the other end of a trunk. `Call` places a call to the phone (`Outbound`: `Ringing`, `Result` with the final status and a `Leg` on 200, `Cancel`); `NextDial` returns the next call the phone placed (`Inbound`: `To`, `From`, `Ring`, `Answer`, `Reject`, `Cancelled`).
- `Config`: a config with one trunk to `Far`, accepted by `Configure`.
- `Account`: that trunk's account id.

`Far` may also implement:

- `Registrar` (`Bindings() int`): the suite then waits for registration and checks unregistration.
- `Securer` (`SecureConfig()`, `AnswerPlain(bool)`): the secure cases run, including a far side that answers without crypto.
- `Attacker` (`Stranger`, `Replay`, `Malformed`, `Oversized`): each sends a hostile INVITE; none may become an offer or stop the phone from taking the next real call.

Status codes the far side reports are `CodeAnswered`, `CodeBusy`, `CodeDeclined`, `CodeUnavailable`, `CodeCancelled` and `CodeNotAccepted`.

## What it covers

Registration success, auth failure, sorting and unregistration; an invalid config changing nothing; incoming calls answered with frames and DTMF both ways, hung up by either side, cancelled by the caller (`Gone`, then `Answer` is `ErrClosed`), rejected with every `Reject` code, and anonymous callers; outgoing calls answered, busy, declined, unanswered, cancelled by the context, and invalid requests; leg input checks; `MaxCalls` and `MaxOffers`; strangers and attacks; secure trunks; `Close`.

Run it with `go test` in the implementation's package; each case waits at most 5 s.
