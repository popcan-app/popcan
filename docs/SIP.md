# Your own SIP server

Popcan signs in to a SIP server like a phone (Calls and messages, Numbers, Accounts). The line works through address translation and needs no port of Popcan open for SIP; the sound comes through UDP port 20000 ([README](../README.md)).

## How calls find Popcan

Popcan runs in a container, so its own address means nothing to a server outside. It takes the address the server names in its answer to the sign-in (`received` and `rport` of the `Via` header, RFC 3581) and asks to be called there:

- **UDP:** the address and port the router gave Popcan.
- **TCP and TLS:** the far end of the connection Popcan signed in by. No new connection can be opened to it. The server has to use the one that is open, as RFC 5923 describes, and a server that looks for an open connection to the address of the contact finds it.

A connection that ends is opened and signed in anew within seconds.

## When calls do not arrive

The account says "Incoming calls may not arrive" when a server over TCP or TLS did not name an address. A server can also name one and still not use the open connection; Popcan cannot see that. In both cases the server has to send calls over the connection the sign-in came by:

- **Asterisk** (`pjsip.conf`): `rewrite_contact=yes`, and for UDP also `force_rport=yes`, on the endpoint.
- **Another server:** look for the setting for phones behind NAT that replaces the contact of a sign-in with the address it came from.
- A proxy or load balancer in front of the server has to keep the connection and pass calls back through it.

## A FRITZ!Box

Popcan makes itself a telephone on the box and signs in to it over UDP at port 5060, because the box has no TLS for telephones. The password is one Popcan made for this telephone alone; it never leaves the home network, and neither does the sound between Popcan and the box, which is not encrypted.

- The box calls its telephones over UDP, also when a router stands between: Popcan sends an empty packet every 20 seconds, so that the router does not forget the way in. After a restart of the box Popcan signs in again by itself.
- Behind such a router the box is told to send the sound to the address it sees Popcan at. Whether the sound arrives depends on the router keeping the port, or on the box answering where the sound comes from.
- Numbers are dialled with `00` and the country. A caller the box shows without a country gets that of the line.
- A box lets a new telephone call only numbers of its own country, and one that was not told its country takes every number with `00` for a call abroad. Popcan lifts that rule for its own telephone when it makes it; other telephones keep theirs. Before a call that may cost more Popcan still asks.
- Emergency numbers are refused as on every line.
- The code of a confirmation is dialled by Popcan itself and is in no list of calls.
