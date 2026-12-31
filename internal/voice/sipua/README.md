# sipua

`voice.Phone` over SIP: trunks to providers. Signalling is `github.com/emiago/sipgo`; RTP, SDP and SRTP are pion. Pure Go, no cgo.

## Construction

`New(Options) *Phone`. Every field is optional:

- `Log`: where the phone logs (ids, counts, status codes, never header content); discarded when nil.
- `Now`: the clock for registration timing; `time.Now` when nil.
- `TLS`: client TLS settings for secure trunks (roots, minimum version); the server name is set per trunk from its host.
- `RingLimit`: how long an offer rings before it is rejected with 480 (3 minutes, also the cap).
- `DialLimit`: how long `Dial` waits for an answer before `ErrNoAnswer` (3 minutes, also the cap).
- `Contacts`: a file that keeps the contacts servers may still have; empty keeps them in memory.
- `RetryMin`, `RetryMax`: registration backoff after a failure (2 s and 5 min).
- `Awake`: how often a line over UDP behind address translation sends an empty packet (20 s).

## Guarantees beyond the contract

- **Trunks.** The name of a server is looked up again after a failed registration; an address that is still in the answer stays unless nothing answered there, then the next one is tried. Each registration gets a fresh Contact user (`p` and 32 random hex digits); an INVITE to any other user is answered 404 and never becomes an offer, compared in constant time. Registration asks for 10 minutes (at least 60 s), refreshes at half of what the provider granted by the wall clock (a machine that slept registers again within a second or two of waking), learns from `received`/`rport` at which address the server sees it, over UDP, TCP and TLS alike, and re-registers once with it, and retries with exponential backoff between `RetryMin` and `RetryMax`. A registration that fails says why with a `voice.RegError`: 401, 403 or 407 after a password was sent is `auth`, 404, 410 or 604 an unknown user, and errors of the name lookup, the certificate and the connection have their own. A trunk removed by `Configure` unregisters (`Expires: 0`) in the background. The From user of an outgoing call is `DialRequest.From` when set, else the account's `Username`; digest uses `AuthUser` when set. Caller identity is taken from `P-Asserted-Identity` before `From`, `Privacy: id|header|user` and `anonymous` users mark the caller anonymous, and `verstat` maps to `Verified`.
- **Media.** Each leg is a route on the shared port `Options.Sound` (a free port of its own when nil), offered as PCMU, PCMA and telephone-event 101. Packets are accepted only from the address in the far side's SDP or its signalling address; the first valid one latches where audio is sent. Incoming payloads are re-chunked into 160-byte frames; at most 50 frames wait for the reader, older ones are dropped. DTMF goes out as RFC 4733 (four updates and three end packets) and comes in from RFC 4733, deduplicated by RTP timestamp, or from SIP INFO (`application/dtmf-relay`, `application/dtmf`). SRTP keys are fresh per leg and SRTP replay protection is on.
- **Connections.** Over TCP and TLS a registration names the connection in use, and a closed one is noticed within a second. The registration is then `failed` with `connect` and tried again: at once after a connection that lasted ten times `RetryMin`, otherwise after `RetryMin`, twice as long each time up to `RetryMax`. A connection on which a registration got no answer in time is closed, so the next attempt opens a new one.
- **Behind address translation.** Over TCP and TLS the address the server sees is its own name for the open connection, so a server that calls the contact finds that connection. When its answer names none, the contact is the local address and `Registration.Unseen` is set: calls then arrive only when the server sends them over that connection by itself.
  Over UDP a line that is seen at another address than its own sends an empty packet every `Awake` (20 s), so that the router keeps the way in. When a server at a private address sees the line at a private one, that one is named for the sound.
- **One live contact.** A new connection makes a new contact. Its first registration also ends the contacts of ours the server may still have, with `expires=0` behind the new one. When the server refuses that, they are ended in a request of their own and the new contact is registered alone. The forms the server gives a contact with our random user count as ours. Only contacts of this phone are named, never `*`, since other phones may use the account.
- **After a crash.** With `Options.Contacts` the contacts are kept in a file (mode 0600, at most 8 a line, until they expire) and taken back by the next process. A trunk that replaces another takes back that one's contacts, never the other way round.
- **Caps.** SIP messages 8 KiB, 64 headers, 1–8 Via, Call-ID 128 bytes, exactly one From, To, Call-ID and CSeq; SDP 4 KiB, 128 lines, 8 media sections, 32 formats, 8 crypto lines; RTP packets 1500 bytes. A request over a cap gets 400; an INVITE that repeats a Call-ID and From tag already seen (the last 512) gets 482.
- **Failure.** Every handler and goroutine that reads the network recovers from panics. `Close` rejects ringing offers with 480, hangs up legs, unregisters trunks and is idempotent.

## Quirks

- An INVITE without SDP (late offer) is refused with 488.
- The Contact token stops strangers that do not see the signalling; on a plain transport an on-path observer can read it, so use secure trunks where that matters.
- sipgo's global default logger is replaced with a discarding one when the package loads, because sipgo logs message content at debug and warn level.
- sipgo keeps one UDP connection entry per source address it has heard from; they are released with the listener.
