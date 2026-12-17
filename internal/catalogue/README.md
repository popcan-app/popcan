# catalogue

The contract (MOD-1) of the places apps come from. `internal/appstore` is the only consumer: it names the sources, gives out picture references and compares versions with the phone.

A `Source` describes itself (`Info`, never slow), searches, gives one store page and, when it has them, reviews. It is also exactly one of:

- `Downloader`: Popcan fetches the file, checks size, SHA-256 and signer, and installs it (F-Droid);
- `Installer`: the store's own app on the phone installs (Google Play, `play`). It gets an `Order` and reports `Progress`; `ErrInterrupted` means that the phone knows nothing of the install any more, `RefusedError` has the phone's code, and a context cancelled with `ErrStop` stops the download on the phone too.

What an implementation guarantees:

- Everything a store writes is untrusted (SEC-2). Texts come back as `Block`s through `storetext` (plain text, no HTML), links only as `http` or `https` without credentials, lists within the caps of the package, strings without control characters. A list is never nil.
- A field a store does not have stays empty; `Ads`, `InAppPurchases` and `Ratings` are pointers, so "does not say" differs from "none".
- A source that cannot answer returns `UnavailableError` with one of `Reasons` and nothing the store said.
- Picture addresses are `https` and stay on the server: `Picture.URL` is never in JSON, `Picture.Ref` is empty until `appstore` fills it.
- The same data gives the same answer in the same order; `Page.Next` is opaque to the caller and a made-up page is `ErrInvalid`.
- `Versions` are newest first, at most one is `Suggested`, and exactly one when the app is `Installable`.

Run the suite from an implementation's test: `cataloguetest.Run(t, func(t *testing.T) cataloguetest.Fixture { … })`. It also covers a source that is away.
