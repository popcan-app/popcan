# telephony/twilio

Twilio Programmable Messaging (`api.twilio.com`, API version 2010-04-01). Credentials: `Account` is the Account SID (`AC` + 32 hex), `Secret` the auth token (also the webhook key).

- `Numbers`: `GET IncomingPhoneNumbers.json`, capabilities from `capabilities.sms` and `capabilities.voice`.
- `Send`: `POST Messages.json` with `From`, `To`, `Body`.
- `Poll`: `GET Messages.json?To=<number>&DateSent>=<day>`, inbound only, following `next_page_uri` for at most 5 pages and only within the same account path. `DateSent>` has day granularity; the caller deduplicates by `MessageSid`.
- `Webhook`: the number's "A message comes in" URL. `X-Twilio-Signature` must equal `base64(HMAC-SHA1(auth token, URL + every POST parameter name and value, sorted by name))`, computed over the exact public URL Twilio called (the Numbers service rebuilds it from `server.origin`). A request whose `AccountSid` is another account is refused. The reply is an empty TwiML `<Response>`.
