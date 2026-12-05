# telephony/twilio

Twilio Programmable Messaging (`api.twilio.com`, API version 2010-04-01). Credentials: `Account` is the Account SID (`AC` + 32 hex), `Secret` the auth token (also the webhook key).

- `Numbers`: `GET IncomingPhoneNumbers.json`, capabilities from `capabilities.sms` and `capabilities.voice`.
- `Send`: `POST Messages.json` with `From`, `To`, `Body`; `price` and `price_unit`, when already set, become the message's cost (Twilio reports it negative and usually only later, so it is often missing).
- `Price`: `GET Messages/{SM or MM sid}.json`; `price` (made positive) and `price_unit` once Twilio has priced the message.
- `Calls`: `GET Calls.json?StartTime>=<day>`, following `next_page_uri` like `Poll`; `outbound-*` directions are outgoing; `no-answer` and `canceled` are missed.
- `Balance`: `GET Balance.json`, and the month's spend from `GET Usage/Records/ThisMonth.json?Category=totalprice` (left out when that call fails).
- `Release`: `DELETE IncomingPhoneNumbers/{PN sid}.json`.
- `Poll`: `GET Messages.json?To=<number>&DateSent>=<day>`, inbound only, following `next_page_uri` for at most 5 pages and only within the same account path. `DateSent>` has day granularity; the caller deduplicates by `MessageSid`.
- `Webhook`: the number's "A message comes in" URL. `X-Twilio-Signature` must equal `base64(HMAC-SHA1(auth token, URL + every POST parameter name and value, sorted by name))`, computed over the exact public URL Twilio called (the Numbers service rebuilds it from `server.origin`). A request whose `AccountSid` is another account is refused. The reply is an empty TwiML `<Response>`.
