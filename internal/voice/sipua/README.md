# sipua

`voice.Phone` over SIP: trunks to providers and the built-in endpoint where the owner's SIP phones register. Signalling is `github.com/emiago/sipgo`; RTP, SDP and SRTP are pion. Pure Go, no cgo.

## Construction

`New(Options) *Phone`. Every field is optional:

- `Log`: where the phone logs (ids, counts, status codes, never header content); discarded when nil.
- `Now`: the clock for nonces, contact expiry and registration timing; `time.Now` when nil.
- `TLS`: client TLS settings for secure trunks (roots, minimum version); the server name is set per trunk from its host.
- `Certificate`: the certificate a secure endpoint serves; a self-signed ECDSA P-256 one is made in memory when nil.
- `RingLimit`: how long an offer rings before it is rejected with 480 (3 minutes, also the cap).
- `DialLimit`: how long `Dial` waits for an answer before `ErrNoAnswer` (3 minutes, also the cap).
- `RetryMin`, `RetryMax`: registration backoff after a failure (2 s and 5 min).

`EndpointPort()` reports the port the endpoint listens on, useful when `Endpoint.Listen` asks for port 0.

## Guarantees beyond the contract

- **Trunks.** Each registration gets a fresh Contact user (`p` and 32 random hex digits); an INVITE to any other user is answered 404 and never becomes an offer, compared in constant time. Registration asks for 10 minutes (at least 60 s), refreshes at half of what the provider granted, learns its public address from `received`/`rport` and re-registers once with it, and retries with exponential backoff between `RetryMin` and `RetryMax`. A trunk removed by `Configure` unregisters (`Expires: 0`) in the background. The From user of an outgoing call is `DialRequest.From` when set, else the account's `Username`; digest uses `AuthUser` when set. Caller identity is taken from `P-Asserted-Identity` before `From`, `Privacy: id|header|user` and `anonymous` users mark the caller anonymous, and `verstat` maps to `Verified`.
- **Endpoint.** UDP and TCP on the same port, or TLS only when `Endpoint.Secure`. Digest (MD5, `qop=auth`) per `voice.User`; nonces live 5 minutes, at most 256 are outstanding, each `nc` must grow and a nonce without `qop` is single use; a reused or unknown nonce is answered with a fresh `stale=true` challenge, a wrong password or an unknown user with 403. Nothing is recorded until every check passed. At most 8 bindings per user, expiry clamped to 60–3600 s; the User-Agent is cleaned through `textcap`. Changing or removing a user drops their bindings. Calls from a registered user arrive as offers with `Account() == voice.EndpointAccount`, `From().Number` = the user and `To()` = the dialled number (484 when it is not a valid number). `Dial` to the endpoint forks to every binding: the first answer wins and the others are cancelled (or hung up if they answered at the same time); a 6xx from any binding ends the fork with `ErrDeclined`.
- **Media.** One UDP socket per leg, an even port chosen at random from `Media.PortMin`–`PortMax` (64 attempts), offered as PCMU, PCMA and telephone-event 101. Packets are accepted only from the address in the far side's SDP or its signalling address; the first valid one latches where audio is sent. Incoming payloads are re-chunked into 160-byte frames; at most 50 frames wait for the reader, older ones are dropped. DTMF goes out as RFC 4733 (four updates and three end packets) and comes in from RFC 4733, deduplicated by RTP timestamp, or from SIP INFO (`application/dtmf-relay`, `application/dtmf`). SRTP keys are fresh per leg and SRTP replay protection is on.
- **Caps.** SIP messages 8 KiB, 64 headers, 1–8 Via, Call-ID 128 bytes, exactly one From, To, Call-ID and CSeq; SDP 4 KiB, 128 lines, 8 media sections, 32 formats, 8 crypto lines; Authorization 2 KiB and 16 parameters; RTP packets 1500 bytes; 64 TCP/TLS connections per listener. A request over a cap gets 400; an INVITE that repeats a Call-ID and From tag already seen (the last 512) gets 482.
- **Failure.** Every handler and goroutine that reads the network recovers from panics. `Close` rejects ringing offers with 480, hangs up legs, unregisters trunks and is idempotent.

## Quirks

- An INVITE without SDP (late offer) is refused with 488.
- `Endpoint.Secure` means TLS only: a phone that registers over UDP or TCP is not heard.
- The Contact token stops strangers that do not see the signalling; on a plain transport an on-path observer can read it, so use secure trunks where that matters.
- sipgo's global default logger is replaced with a discarding one when the package loads, because sipgo logs message content at debug and warn level.
- sipgo keeps one UDP connection entry per source address it has heard from; they are released with the listener.
