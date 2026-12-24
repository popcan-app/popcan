# soundport

The one UDP port all call sound uses (DECISIONS 260): the panel's WebRTC legs and the RTP of every SIP leg.

## API

- `NewHolder(host, number, log)`: opens the port when `Get` is first called and again when `number` answers something else, which closes the old port and the sound of the calls on it. Number 0 is any free port, an empty host every address.
- `Port.ICE()`: the mux for `pion/webrtc`; it finds a browser's leg by the ICE user fragment, then by its address.
- `Port.Open()`: a `Route` for one SIP leg, with the read and write methods of a UDP socket. It gets nothing before `Expect`.

## Whose packet is it

What ICE does not know goes to a SIP leg by its source, in this order: the leg that latched on to exactly this source and stream (SSRC); the leg whose session description named the source; the only leg that latched on to the source, when its stream changed; the only leg not latched yet that allows its host, for a far side behind NAT. When two legs fit equally the packet is dropped, so the sound of one call never reaches another. The stream of an ended call is refused for 30 seconds unless a new call names its source; a phone that calls again from the same port starts a new stream. A `Route` only sorts: the leg still checks each packet (SRTP, payload type) before it latches.

## Limits

- At most 32 routes, 64 packets waiting per route, newer ones dropped; the reader never waits for a leg.
- Two calls set up at the same moment with one provider that sends from ports it did not announce stay silent until one of them ends. Providers that announce their port are not affected.
- The port has the same number outside: a NAT or container in between must forward it unchanged.
