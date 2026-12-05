# exits/exitstest

Conformance suite for `exits.Pool`. An implementation's tests call `exitstest.Run(t, factory)`, where the factory
returns a `Harness` for a fresh pool:

- `Pool`: the pool under test (closed by the suite);
- `Spec(t, id)`: a valid spec that comes up and reaches `Target`; every call has its own private key;
- `DeadSpec(t, id)`: a valid spec that never comes up;
- `Target`: an `ip:port` echo server reachable through an up exit;
- `Wait`: how long an exit may take to come up (default 15 s).

The suite checks: unknown exits (`ErrUnknown` from `Dial` and `Probe`, empty `Health`), dialing and probing through an
up exit (echo, `Health` up with latency and byte counts), a down exit refusing with `ErrDown` and never falling back,
only TCP to IP literals, `Apply` idempotence (an open connection survives re-applying the same set), removal, hostile
sets (same private key twice, duplicate, reserved or invalid ids, unknown kind, reconnect over five minutes, too many
exits) refused with `ErrSpec` while the running set stays, concurrent `Dial`, `Health` and `Apply` under `-race`, and
`ErrClosed` after `Close`.

`WaitUp`, `Echo` and `EchoServer` are helpers for implementations' own tests.
