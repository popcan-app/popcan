# telephony/plivo

Plivo (`api.plivo.com/v1/Account/{auth_id}/`). Credentials: `Account` is the Auth ID (10–40 upper-case letters and digits), `Secret` the Auth Token, which is also the webhook signing key. Requests use HTTP basic auth.

- `Numbers`: `GET Number/` (20 a page, at most 10 pages); `sms_enabled` and `voice_enabled` give the capabilities.
- `Send`: `POST Message/` with JSON `src`, `dst` (digits without `+`) and `text`; the first `message_uuid` is the remote id. Plivo returns no price when it queues a message, so the cost is missing.
- `Price`: `GET Message/{message_uuid}/`; `total_amount` in USD once it is above zero (Plivo shows zero until the message is rated).
- `Calls`: `GET Call/?end_time__gte=<since>` (completed calls only, 20 a page, at most 10 pages). `initiation_time` is the start; a call with an `answer_time` is completed, a `hangup_cause_name` with "busy" is busy, an unanswered inbound call is missed, an outbound one missed on "no answer"/"cancel" and failed otherwise.
- `Balance`: `GET /` (the account), `cash_credits` in USD. No month spend.
- `Release`: `DELETE Number/{number}/`.
- `Webhook`: the application's "Message URL" (POST). `X-Plivo-Signature-V3` (one or more comma-separated values) must contain `base64(HMAC-SHA256(auth token, base + "." + X-Plivo-Signature-V3-Nonce))`. The base is `scheme://host/path`, then `?`, then for a URL with a query the sorted `name=value` pairs joined by `&`, a `.` and the sorted POST fields as `namevalue` (the trailing `.` dropped when there are none), else just the sorted POST fields (`BaseString`). It covers the exact public URL Plivo called, so the Numbers service rebuilds it from `server.origin`. A field sent twice is malformed. The scheme has no timestamp, so a replayed request is caught by the Numbers store through `MessageUUID`. Only `Type=sms` (or no type) with a `MessageUUID` becomes a message; other callbacks are acknowledged and dropped.
- No polling: the adapter does not list received messages, so a server behind NAT needs the relay or another public URL.

Unverified against a live account: the timezone suffix of `initiation_time` (both `+05:30` and none are read; no suffix means UTC).
