# softphone

The owner's browser softphone as a `voice.Leg` (see `internal/voice`), over WebRTC with `github.com/pion/webrtc/v4` (MIT). The panel creates an `RTCPeerConnection` with one microphone track, sends its offer, and gets back a complete answer; audio then flows directly between the browser and the server by UDP, encrypted with DTLS-SRTP.

## API

- `New(Options) *Softphone`. Options:
  - `Media`: `PortMin`–`PortMax` is the UDP range ICE binds to (both zero means any ephemeral port); `PublicIP`, when set, replaces the host candidates' address in the answer (1:1 NAT).
  - `Log`: ids, codecs, states and end reasons only.
  - `Interfaces`, `IPs`: optional filters on the interfaces and addresses ICE gathers on. Setting `IPs` also allows loopback candidates, which is how the tests pin everything to `127.0.0.1`.
  - `ConnectTimeout`: how long ICE and DTLS may take after the answer (default 20 s).
  - `MaxLegs`: peer connections alive at once (default 4).
- `(*Softphone) Accept(ctx, offerSDP, prefer) (answerSDP, leg, err)`: answers the offer with ICE gathering complete (no trickle), so the answer is final. `ctx` bounds only the gathering.

## Guarantees

- **Codecs.** Only `PCMU`, `PCMA` (8 kHz, mono) and `telephone-event` are registered. The leg uses `prefer` when the offer's audio section has it, else the other G.711 codec; the answer carries exactly that codec plus `telephone-event`. An empty or unknown `prefer` means `PCMU`.
- **Offers.** An offer larger than `MaxOfferSize` (64 KiB), unparsable, with more than 16 media sections or more than one active audio section is `voice.ErrInvalid`; an offer with no active audio section or no G.711 codec in it is `voice.ErrCodec`. Video sections are rejected in the answer (port 0); data channels the browser opens are closed at once. A refused offer holds no slot. A panic while answering is recovered and reported as `voice.ErrInvalid`.
- **Ready.** `Ready` is closed once ICE and DTLS are up, so sound goes both ways, and never on a leg that did not get there.
- **Limits.** Beyond `MaxLegs` live legs `Accept` returns `voice.ErrTooMany`; a slot is released when the leg ends, whatever ended it.
- **Reading.** `ReadFrame` returns 160-byte G.711 frames from the browser's RTP in arrival order. Payloads of any length up to 1200 bytes are re-split into 20 ms frames (10 ms and 30 ms packetization work); a remainder shorter than a frame waits for the next packet. Packets with another payload type, empty or oversized payloads are dropped. At most 25 frames (0.5 s) wait for the reader; newer frames are dropped beyond that. No jitter buffer and no reordering: the caller paces and fills gaps.
- **Writing.** `WriteFrame` sends one RTP packet per 160-byte frame with its own random initial sequence number and timestamp, the timestamp advancing by 160 per frame and the marker bit on the first. Before the connection is up, frames are dropped. It never waits for the network.
- **DTMF from the browser.** RFC 4733 `telephone-event` packets (as sent by `RTCDTMFSender.insertDTMF`) become digits on `DTMF()`: each event is delivered once, keyed by its RTP timestamp, so repeated and end packets do not repeat it. Events above 15 are ignored. The channel holds 16 digits and is closed when the leg ends.
- **DTMF towards the browser.** `SendDTMF` validates the digit and is otherwise a no-op returning `nil`: browsers do not play received `telephone-event` packets, so the owner hears nothing either way. A caller that wants an audible tone mixes it into the audio.
- **Ending.** The leg ends (`Done` closed, `ReadFrame` and `WriteFrame` return `voice.ErrClosed`, `DTMF` closed) on `Hangup` (idempotent), when the browser closes the connection, when ICE fails (3 s without traffic marks it disconnected, 5 s more marks it failed), or when the connection is not up within `ConnectTimeout`.
- **Privacy.** SDP, candidates and audio never reach logs or errors.

## Quirks

- The browser must reach the server by UDP on the port range, at the address in the answer. Behind NAT, forward the range and set `PublicIP`; no STUN or TURN server is used.
- Chromium hides the browser's own address behind an mDNS `.local` name until microphone permission is granted; the server resolves such names (pion's default query-only mDNS mode), which works only on the same link. Ask for the microphone before creating the offer.
- The offer is parsed twice: a capped inspection of the audio section (`inspectOffer`, fuzzed) and then pion's own parser.
