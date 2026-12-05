# telephony/zadarma

Zadarma (`api.zadarma.com`). Credentials: `Account` is the API key, `Secret` the API secret (Zadarma signs webhooks with the same secret).

- API calls carry `Authorization: <key>:<signature>`, where the signature is `base64(hex(HMAC-SHA1(secret, path + query + md5_hex(query))))` over the sorted, form-encoded parameters (`Sign`; note the base64 of the hex string, not of the raw digest).
- `Numbers`: `GET /v1/direct_numbers/`; every number is marked SMS and voice (Zadarma does not say which numbers take SMS; receiving is switched on per number in its panel).
- `Send`: `POST /v1/sms/send/` with `number`, `message` and `caller_id` when the line has a number.
- `Webhook`: the "other PBX events" URL set in Zadarma's panel with SMS enabled. `GET ?zd_echo=X` answers `X` (Zadarma's URL check; markup is refused). `POST` with `event=SMS` and `result`, a JSON object with `caller_id`, `caller_did` and `text`; the `Signature` header must equal `base64(hex(HMAC-SHA1(secret, result)))`. There is no timestamp, so a replayed request is caught by the Numbers store (the remote id is a hash of `result`). Other events are acknowledged and dropped.
- No polling: Zadarma has no API that lists received SMS. A server behind NAT needs the relay or another public URL.

Unverified against a live account: the exact shape of `result` (Zadarma publishes no raw sample); the adapter expects the JSON form its PHP and Python clients sign.
