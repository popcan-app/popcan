# telephony/zadarma

Zadarma (`api.zadarma.com`). Credentials: `Account` is the API key, `Secret` the API secret (Zadarma signs webhooks with the same secret).

- API calls carry `Authorization: <key>:<signature>`, where the signature is `base64(hex(HMAC-SHA1(secret, path + query + md5_hex(query))))` over the sorted, form-encoded parameters (`Sign`; note the base64 of the hex string, not of the raw digest).
- `Numbers`: `GET /v1/direct_numbers/`; every number is marked SMS and voice (Zadarma does not say which numbers take SMS; receiving is switched on per number in its panel).
- `Send`: `POST /v1/sms/send/` with `number`, `message` and `caller_id` when the line has a number.
- `Send` reads `cost` and `currency` from the answer as the message's cost. Zadarma has no message lookup, so it is not a `PriceLookup`.
- `Balance`: `GET /v1/info/balance/`; the month's spend is `GET /v1/statistics/?cost_only=1` from the first of the month (UTC).
- `Calls`: `GET /v1/statistics/pbx/?version=2` once with `call_type=in` and once with `call_type=out`, at most 30 days back (Zadarma's limit) and 1000 rows each; `clid` is the caller, `destination` the called number, `disposition` gives the status (`answered`, `busy`, `no answer`/`cancel` as missed, everything else failed). Zadarma allows 3 statistics requests a minute, so the Numbers service lists calls every 10 minutes. `callstart` is read as UTC. An outgoing call's `clid` is often a PBX extension (not an E.164 number); the Numbers service then files the call under the account's only voice line, or drops it when there are several.
- No release: Zadarma has no API that gives a number back; Popcan only unlinks it.
- `Webhook`: the "other PBX events" URL set in Zadarma's panel with SMS enabled. `GET ?zd_echo=X` answers `X` (Zadarma's URL check; markup is refused). `POST` with `event=SMS` and `result`, a JSON object with `caller_id`, `caller_did` and `text`; the `Signature` header must equal `base64(hex(HMAC-SHA1(secret, result)))`. There is no timestamp, so a replayed request is caught by the Numbers store (the remote id is a hash of `result`). Other events are acknowledged and dropped.
- No polling: Zadarma has no API that lists received SMS. A server behind NAT needs the relay or another public URL.

Unverified against a live account: the exact shape of `result` (Zadarma publishes no raw sample); the adapter expects the JSON form its PHP and Python clients sign.
