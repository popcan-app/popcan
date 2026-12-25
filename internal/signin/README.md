# signin

Sign-ins agents ask for and never see (DECISIONS 138): the request, the owner's one answer, and typing a value where it belongs.

## Flow

1. `Request` (tool `credentials_request`, skill module `signin.request`) names an app or a site, the fields and a reason. Stash, the one-time codes of a login or a code that just arrived answers at once; otherwise a row in `signin_requests`, an Inbox item and a card ask the owner. The same caller asking for the same place and fields again gets its open request.
2. `Answer` takes the first answer from anywhere and closes every copy in one transaction with the Stash write. What the owner types in the panel is good for one time (`once:<request>`) unless they choose to keep it (`Save`), on a card in a client too. `OnPhone` leaves the request open for at least 30 minutes while the owner signs in on the phone, and `SignedIn` ends it (`phone:<request>`, nothing to type, and `Fill` answers `ErrByOwner`, which tools and skills hear as `byOwner`). `api.go` is the panel's way (the owner's session only); `credentials_answer` is the card's.
3. `Fill` types one field through the phone (`internal/app/signinphone.go`).

`Key` (`key.go`) opens the one field of a secret slot for a header of a request the server makes (DECISIONS 291). `me` is refused, and so is an entry that is not for the Android profile the run works in, also in a slot all profiles share (DECISIONS 356); `KeyAccess` says when the owner is to be asked first, which the caller does (DECISIONS 306). It masks the value from then on.

A caller with nobody watching gives a code up to half a minute to arrive before the owner is asked, when the code is all that is missing.

A request lives 10 minutes in a live chat and a day for an unattended caller. A reference (`stash:<slug>` or `code:<request>`) works for a day, and only for the caller that asked.

## Guarantees

- `seal.go` is the only place that opens what a card sent: HPKE (RFC 9180) base mode, DHKEM(P-256, HKDF-SHA256), HKDF-SHA256, AES-128-GCM, from Go's `crypto/hpke`. `info` is each part after its length (4 bytes, big endian): `popcan sign-in v1`, request id, package, site, then the asked fields in order. A message for another request, place or form does not open. `testdata/page-sealed.json` is sealed by the card's own code, and tests on both sides use it.
- The request's private key is sealed under the Stash key and wiped when the request closes. Plain values from a card are refused, and no error repeats what was sent.
- The answer code of a card travels in `_meta` alone. Choosing a saved sign-in is possible only in the panel.
- A one-time code, or a sign-in typed for one time (30 minutes), stays in memory until it is typed, is never written down, and is given back only when typing was refused.
- An answer that came through a client never replaces a password Stash already has: it becomes an entry of its own. Nor can it make another signer of the app trusted; only the owner's own session does that.
- The owner's answer about signing in comes first (`Deps.Policy`, DECISIONS 303): `never` refuses requests and typing, `ask` offers what is saved to the owner instead of using it, and picking a saved one, or typing one to keep, covers the same caller, chat and place for `ApprovedTTL`, a code included. What was typed for one time covers its own request alone.
- What is saved for the owner alone (`me`) is not among the sign-ins offered for an agent's request, with or without a slot.
- With `saved`, Stash answers without asking only when exactly one entry is bound to that app or site, it is open to agents and skills, and the app's signing certificate is the one its sign-in was first used with.
- `Mask` knows the values typed in the last 30 days (codes: 20 minutes) and learns them again at start. It takes them, and their JSON, URL and base64 forms, out of trees, screenshots, logs, traffic, traces, runs, artifacts, tapes, tool results and REST answers to anyone but the owner. Logins stay readable. A secret under 4 characters is hidden only where it is the whole value. The start of a secret that a length limit cut off is hidden too, from 6 characters. Names of JSON fields stay when a secret merely starts like them, and so does a word at the end of a text or value that nothing marks as cut, when it is letters only and at most half of the secret (DECISIONS 364).
- A text field a secret was typed into is hidden for a day whatever it holds: an app may show a password, and one changed letter would make it a value the mask does not know. A field without an id stands for all such fields of its app.
- `Mask.Start` is for a text that is still being written: it also leaves out an end that may be the start of a secret.
- `Mask.Shot` is the only way a picture of the screen goes to anyone but the owner.
- Logs and the audit hold the caller, the action and the app or host, never a value.

Fuzz targets: `FuzzOpenSealed`, `FuzzCleanSite`, `FuzzMask`. `TestTheValueIsNowhere` in `internal/app` runs the whole flow with a marked password against an app that shows it, logs it and sends it, and then searches every place agents, clients and the disk have.

## Slots

`Request` may name a Stash slot instead of a place (DECISIONS 150). A filled slot answers at once, an empty one asks the owner, and the entry saved by the answer fills the slot. A card slot is never asked for on a card: empty means refused. `card number`, `card cvc`, `card expiry` and `card holder` are typed like any other field and known to `Mask`, which also hides a card number written in groups.

## When whoever asked is gone

`Deps.Ended` says why an answer cannot reach the run, chat or program that asked; `EndedNow` looks closer before a yes counts. `EndRun` takes back the open requests of one run, `EndGone` those of everybody who is gone. The item in the Inbox keeps the reason, and a late answer is 409 `no-effect`. Nothing that was typed is saved then. `internal/app/ended.go` decides who is gone (DECISIONS 363).
