# telephony

The contract between Numbers and a phone-number provider: `Provider` lists the account's numbers, sends one SMS and turns one inbound webhook request into events; a provider that can list received messages also implements `Poller`, so a server without a public URL still receives SMS. Implementations: `zadarma`, `twilio`, `telnyx`, `vonage`, `plivo`, and `fritzbox`, a box in the owner's home. The conformance suite is `telephonytest`.

Optional interfaces: `CallLister` lists the account's call records (read-only history; no adapter places, answers or records calls), `Releaser` gives a number back to the provider, `Accountant` reports the balance and, where the provider has it, this month's spend, `PriceLookup` reports the price of a sent message by its remote id once the provider has rated it (Twilio, Plivo, Telnyx). `Event` carries either a `Message` or a `Call` (direction, status, duration), and `CapVoice` marks numbers that can take calls.

`IsEmergency` knows the emergency numbers of every country, also behind codes that hide the caller, an outside line or a country code. Calls and SMS both ask it.

## What an implementation must do

- `Credentials` hold `Account` (account id or API key name), `Secret` (auth token, API secret or API key) `Key` (a separate webhook verification key when the provider has one) and `Host` (the address of a provider in the owner's home). Which field means what is the adapter's README.
- `Numbers` returns at most 200 numbers in E.164 (`Normalize`), with capabilities.
- `Send` refuses before any network call (`ErrInvalid`) a recipient that is not an E.164 number, an empty text or one over 1600 runes.
- `Webhook` authenticates the request with the provider's signature scheme before reading anything from it; an unsigned, tampered, wrongly keyed or (for timestamped schemes) stale request is `ErrSignature` and yields no events. Text is capped at 1600 runes through `textcap`, numbers go through `Normalize`, at most 50 events per request. Events that are not inbound messages are acknowledged and dropped. The `Reply` is what the provider expects (TwiML for Twilio, an echo for Zadarma's URL check).
- `Poll` returns inbound messages to one number received at or after `since`, oldest first; the caller deduplicates by `RemoteID`.
- `Send` reports the price in `Message.Cost` when the provider returns one with a currency (`Money` holds positive micro-units and an ISO 4217 code), else the zero value; an empty currency means "no price".
- When some parts of a long message were sent and others refused, `Send` returns `ErrPartial` (joined with the refusal's error) together with a `Message` that holds the first sent part's id and the cost of the sent parts. When no part was sent it returns the plain error.
- `Price` refuses (`ErrInvalid`) a remote id that is not in the provider's id format before any network call, and returns `ok == false` while the provider has not priced the message.
- `Calls` returns at most 500 calls started at or after `since`, oldest first, numbers normalized; the caller deduplicates by `RemoteID`.
- `Release` refuses (`ErrInvalid`) a number that is not E.164 before any network call.
- Errors: `ErrAuth` (401/403 or missing credentials), `ErrConnect` (as `ErrUnsure` when the request may have reached the provider), `ErrRejected` (other 4xx), `ErrProvider` (5xx, unreadable responses); they carry no provider text (SEC-3, MOD-6). Responses are read up to 2 MiB.

`ParseMoney` reads a provider's decimal amount (sign kept, so a balance in debt stays negative; at most 6 decimals kept, at most 10^12 either way) and `Currency` keeps a 3-letter code or nothing. Prices and spend go through `Money.Abs`, since Twilio reports charges as negative amounts.

`Normalize` turns a phone number into `+` and 3–15 digits (short codes of up to 6 digits stay without `+`), or an alphanumeric sender id into at most 32 letters, digits, spaces and `-.&`; anything else is empty.

Run the suite with `telephonytest.Run(t, factory)`.
