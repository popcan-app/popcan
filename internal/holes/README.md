# holes

Compares what Popcan runs with OSV, the public database of known security holes, and with CISA's list of holes that are used in attacks (DECISIONS NEXT.).

## What it is asked about

A `Source` lists `Thing`s: a kind, an id, a name and `Package`s with the ecosystem as OSV names it. Kinds are open; a new one needs a `Source` and words in `internal/app/holes.go`, nothing here. `Popcan` is the source of Popcan itself: the Go modules in the build information of the binary, Go's library and `web/THIRD-PARTY`. `internal/app/holes.go` has those of modules (from their locks) and pages (from what they were built of). A skill without packages is not listed: it has only its own code.

A source reaches no network. What it cannot tell stands in `NotRead`, and `Private` packages are never sent.

## What it guarantees

- **Requests** carry names, versions and the ecosystem, no name of Popcan, no cookie and no key, to public addresses only, without following a redirect. Packages of all things go together, sorted, 500 at a time, at most `MaxPackages`.
- **When.** Everything once in `Every` (24 hours), new packages alone within about ten minutes, everything again soon after `Look`. A look that failed is repeated after `Again` (an hour). Nothing is asked while `Options.On` says no.
- **Without the network** every earlier answer stays with its date, and `Problem` says why the last try did not finish. Nothing is told, cleared or forgotten because of it. CISA's list is apart: when it does not come, the last one stays, `attacks` tells from when it is, and it is tried again hourly.
- **Texts** of holes are read again only when they changed. One that cannot be read counts as a hole of unknown severity. At most `MaxTexts` are read in one look, the rest in the next.
- **One hole under several names** (`GO-`, `GHSA-`, `CVE-`) is one, found by its aliases. A withdrawn one is none.
- **States** of a thing: `open` has an urgent hole, `quiet` others, `none` no known one, `unchecked` none that is known while something was not compared. Nothing is ever called safe.
- **Urgent** is a hole used in attacks, a malicious package (`MAL-`), or a critical one with a version that closes it.
- **Cards.** `Hands.Tell` once for each new urgent hole of a thing, `Hands.Clear` when none is left. `PutAway` keeps the card away until there is another one; a hole that is used in attacks since then counts as another.
- **Agents.** `Hands.Give` is tried first where a change of the thing's code can close the hole, at most one thing at each look. `ErrNoAgent` leads to a card, `ErrLater` to another try. After `Given` (3 days) with the hole still there, the owner gets the card.
- **`Closes`** is for `internal/npmget`: true only for exactly the version a text names as closing a hole of an installed version of that npm package, and only when OSV, asked at that moment, knows it neither as malicious nor as having the same hole. Any doubt is a no.

`fixed` is worked out for npm and Go. For other systems it is empty unless the text names a single version.

## API

All for the owner's session alone: `holes-get`, `holes-look`, `holes-put-away`, `holes-give`. Settings: `holes.check` (on), `holes.agent` (off).

Untrusted input (SEC-2): what OSV and CISA answer, with caps, in `FuzzDecodeBatch`, `FuzzDecodeHole` and `FuzzDecodeAttacks`. Titles are cleaned and only shown.

`make network` runs `TestTheRealDatabaseKnowsOldHoles` against the real services.
