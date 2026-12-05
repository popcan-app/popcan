# telephony

The contract between Numbers and a phone-number provider: `Provider` lists the account's numbers, sends one SMS and turns one inbound webhook request into events; a provider that can list received messages also implements `Poller`, so a server without a public URL still receives SMS. Implementations: `zadarma`, `twilio`, `telnyx`. The conformance suite is `telephonytest`.

Calls are part of the model but not built: `Event` carries either a `Message` or a `Call` (direction, status, duration), and `CapVoice` marks numbers that can take calls, so a later call adapter (provider call webhooks, or a SIP endpoint) adds events without changing the store or the panel.

## What an implementation must do

- `Credentials` hold `Account` (account id or API key name), `Secret` (auth token, API secret or API key) and `Key` (a separate webhook verification key when the provider has one). Which field means what is the adapter's README.
- `Numbers` returns at most 200 numbers in E.164 (`Normalize`), with capabilities.
- `Send` refuses before any network call (`ErrInvalid`) a recipient that is not an E.164 number, an empty text or one over 1600 runes.
- `Webhook` authenticates the request with the provider's signature scheme before reading anything from it; an unsigned, tampered, wrongly keyed or (for timestamped schemes) stale request is `ErrSignature` and yields no events. Text is capped at 1600 runes through `textcap`, numbers go through `Normalize`, at most 50 events per request. Events that are not inbound messages are acknowledged and dropped. The `Reply` is what the provider expects (TwiML for Twilio, an echo for Zadarma's URL check).
- `Poll` returns inbound messages to one number received at or after `since`, oldest first; the caller deduplicates by `RemoteID`.
- Errors: `ErrAuth` (401/403 or missing credentials), `ErrConnect`, `ErrRejected` (other 4xx), `ErrProvider` (5xx, unreadable responses); they carry no provider text (SEC-3, MOD-6). Responses are read up to 2 MiB.

`Normalize` turns a phone number into `+` and 3–15 digits (short codes of up to 6 digits stay without `+`), or an alphanumeric sender id into at most 32 letters, digits, spaces and `-.&`; anything else is empty.

Run the suite with `telephonytest.Run(t, factory)`.
