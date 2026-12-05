# telephony/telnyx

Telnyx Messaging v2 (`api.telnyx.com`). Credentials: `Secret` is the API key (Bearer), `Key` the account's webhook public key (base64 Ed25519, from the portal's "Public key" page). `Account` is unused.

- `Numbers`: `GET /v2/phone_numbers?page[size]=250`; SMS when the number has a messaging profile, voice when it has a connection.
- `Send`: `POST /v2/messages` with `from`, `to`, `text`.
- `Webhook`: `message.received` events. `Telnyx-Signature-Ed25519` must verify over `Telnyx-Timestamp + "|" + body` with the public key, and the timestamp must be within 5 minutes. Other events are acknowledged and dropped.
- No polling: Telnyx returns a message's text only by id, so there is nothing to list. A server behind NAT needs the relay or another public URL.
