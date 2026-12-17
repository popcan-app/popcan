# appstore

The places apps can be installed from, as one list: the built-in catalogues (Google Play on the phone, F-Droid) and the F-Droid repositories the owner added for updates (`internal/appupdates`). GitHub sources have no store pages and are left out.

- Sources are `internal/catalogue` contracts; this package adds what only the server knows: picture references (`internal/storepics`), whether the app is on the phone, and what installing each version would do (`new`, `update`, `installed`, `older`, `other-signer`, `unfit`). Only `new` and `update` can be installed.
- The id of an update source for f-droid.org is also accepted and leads to the built-in F-Droid catalogue, so the source of an update opens the store page.
- A pasted link to f-droid.org or play.google.com is answered with `found`, the page it leads to, instead of a search.
- A source that cannot answer is not an error of the API: search, page and reviews answer 200 with `unavailable` and a reason. Installing from it is 503.
- `Install` takes an id and a version from the client and nothing else about the app: package, signers and file come from the source, and `internal/appinstall` checks them again against what the phone read. The source is then followed for updates (`Follow`).
- Pictures are served only by reference, with headers that let a browser do nothing but draw them.
- An app that only an Android profile has can still be installed for the main phone (`new`). `installed.users` says who has it, and `users` of an install where it goes.
