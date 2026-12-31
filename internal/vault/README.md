# vault

Stash (section id `vault`): logins, API keys, notes, personas and cards that agents and skills use. Stored in `stash_entries` with a change history in `stash_history` (the newest 100 changes per entry are kept). A feature of the server that signs in with an entry again and again (`ReadFor`: mail, numbers, calls, VPN exits) is noted once a day; every read by a skill, an agent, a client or the owner is noted (`Resolve`, `Reveal`). A line of the history says what was used (`used`: login, password, code, passkey, value, field, persona) and the `app` or `site` it went to when that is known, never the value.

`stash-get` answers the whole kept history, the last use (`lastUse`: reads only, a look of the owner is none), the skills that use the entry (they have a slot it fills, or may use its code), the owner's MCP services made of those skills, and the alias its email or login name is. A token gets neither the services nor the alias.

## Logins (DECISIONS 302)

A `login` holds a user name, a password, the seed of one-time codes, any number of passkeys, sites, apps, an email and a note. The password and the seed are sealed with the entry; each passkey is a row of `stash_passkeys`, sealed under its credential id, so it can move from one login to another. `has_password`, `has_code` and `passkeys` say what there is without opening anything.

`access` says who may use an entry: `me` (the owner), `ask` (others after asking the owner every time) or `all` (agents and skills too). A new entry is `ask`. A login saved from the owner's answer to an agent is `all`, but not for connected clients (`no_clients`) until the owner closes it and opens it again in the panel. Only the owner, or a client in an entry of its own, changes it.

Entries of Popcan itself (`own`, written through `internal/secrets/stash`: mailboxes, numbers, VPN exits, keys of features) are in no list, count or match, and the API knows nothing of them (`Listed`).

## Joining and taking out

`Join` puts one login into another. The one that is joined stays as a row out of sight (`joined_into`), with its own sealed values, history and slug, and `gave` notes what it added, without values. Its passkeys and slots move, the known certificates of apps are copied, and the stricter of the two `access` holds. Where both hold a different password, code or user name, the caller must say `keep`, and the login that is joined into keeps its own. The joined login may get another name (`name`); taking out gives the old one back unless it was changed since. Two logins that together have more than 50 passkeys, 32 sites or 32 apps are refused with `JoinError` (`too-many-passkeys`, `too-many-sites`, `too-many-apps`). `TakeOut` splits them again, removes what the part had brought as far as it is unchanged, and remembers the pair in `stash_apart`. `stash.otp:<slug>` of a joined login goes on only when that login brought the code.

`Alike` lists likely duplicates: the same registrable site or app, and the same user name or none in one of them. Each pair says what differs (`password`, `code`, `username`), what stops a join (`cannot`), and who may use both. `Tidy` joins only what is certain (`certain`), once per database and after a backup. A failed backup means nothing is joined, and the next hour tries again.

## Recently deleted

`Delete` puts an entry of the owner's list aside for 30 days (`deleted_at`); `Restore`, `Purge` and the hourly `PurgeOld` do the rest. Every reader goes through `get` or a query that asks for live rows, so a deleted or joined entry can be read, filled, signed with or used by nobody. Only `PartToHide` reads it, to keep a value hidden that was typed lately. A deleted entry leaves its slots and keeps its slug. `RemovePasskey` moves one passkey into a login of its own and deletes that one. Popcan's own entries are deleted at once. `Clear` (`stash-clear`, the owner's session signed in recently) deletes the whole list for good, with "Recently deleted" and what was joined; Popcan's own entries stay.

## Earlier values

A change that replaces or empties a value (password, key, setup key for codes, CVC, a field, a persona) keeps the earlier one in `stash_earlier`, in the transaction of the change (`keep`): `Update`, `SaveSignIn` and `BringBack` all go through it. Only what was replaced is kept, sealed under the Stash key and bound to the entry and to that change. User names, notes and other plain columns are not kept, and neither is anything of Popcan's own entries.

Of each entry the last 50 values are kept for each of those who had set them (`secret.Set` names who set each value that is there now, sealed with it), so that a program that changes an entry over and over pushes out only values of its own; reads push out nothing. A copy of an entry has none, deleting an entry for good deletes them, and `stash-export` never has them.

`stash-earlier` lists them without values, for the owner's session alone. `stash-earlier-reveal`, `stash-earlier-restore` and `stash-earlier-forget` need a recent sign-in as `stash-reveal` does. `BringBack` puts back only what that change took, keeps what it replaces and drops the line it came from. No tool, scope or skill reaches any of it, and `stash-get` does not mention it.

## Encryption at rest

Every value (the value, a card's CVC, persona fields) is sealed as one JSON blob with XChaCha20-Poly1305 under a 32-byte key in `$POPCAN_DATA/stash.key`. The key file is created with mode 0600 the first time a value is sealed or opened (not at `popcan openapi`, which builds the app against a temporary directory), and is never written to the database or a backup that leaves the server unencrypted. The entry id is bound as associated data, so a sealed blob copied to another row does not open. Names, slugs, usernames, notes, bindings and card display data (brand, last four digits, holder, expiry) stay plain so the list and detail views work without the key. Losing `stash.key` makes every value unreadable; backups include it (see `internal/backup`).

## Personas and cards

A persona is structured: name, emails, phones, addresses, birthday, extra fields and pickup points with one preferred, at most 20 items per list. It is sealed whole with the value. `stash-get` returns it with every value marked sensitive blanked; `stash-reveal` returns it in full. An update that sends a sensitive item with an empty value keeps the stored value of the item with the same id, so the panel can save edits without holding every secret; a value never moves to another item or to a non-sensitive one. Item ids are `[A-Za-z0-9_-]{1,40}` and unique per list, otherwise the server assigns one; a birthday that is not a real `YYYY-MM-DD` date is dropped, and a preferred id that names no pickup point is cleared. `Resolve` of a persona returns it as JSON. A persona without this form, or with a plain list of fields beside it, is refused: nothing could use such fields.

A card number must be 12 to 19 digits (spaces and dashes allowed) that pass the Luhn check; it is stored as digits, and the last four digits and, when not given, the brand are taken from it on the server.

## Versions

Every entry has a `version` that goes up with each change of its content; reading, revealing or using it is no change. `stash-update` replaces an entry in full, so it must name the version the change was made to, and an earlier one is refused with 412 (`ErrStale`). The panel saves one change after another on top of the last answer, and shows the entry as it is now when somebody else changed it.

## References

A value may be a reference instead: `env:NAME` (an environment variable of the server process) or `file:/absolute/path` (at most 64 KiB, trailing newline trimmed). References are resolved only when a value is used or revealed; the reference itself is shown in the panel. Only the owner's session sets, changes or replaces one (`ErrOwner`). At every read the file is refused when it lies, after links are followed, in the folder of `stash.key`. Values that other parts of Popcan store through `internal/secrets/stash`, and those of an import, are kept as they are typed (`Literal`), never as references.

## Access

- Lists and `stash-get` never carry values; secret persona fields are blanked.
- `stash-reveal` and `stash-otp` need the owner's own session, signed in within `stash.revealMinutes` (default 10); otherwise 428 (sign in again) or 403 for API tokens. Each reveal is recorded in the history.
- API tokens with `stash.write` may create entries (an agent saving a login after a sign-up) and change their own. In an entry somebody else made, or the owner edited since, they may change the name, username, note and value, never the slug, access, face of a card, sites, apps or reference, and it stays the other's. They delete only their own entries and never a passkey (DECISIONS 255). Joining, taking out, bringing back and deleting for good are for the owner's session. Only the owner imports. `snippet` is the line for skills of a login with one-time codes; no other entry has one, because nothing else is handed to a skill.
- `Resolve(ctx, slug, actor)` is the in-process way for skills and agents to read a value (of a login the password, never the code); every read is recorded, and an entry with `me` opens for the owner alone. `OTPBySlug(ctx, slug, profile, actor)` returns only the current code of a login that may be used in the Android profile the run works in, else `ErrClosed` (without a seed it is `ErrInvalid`), never the password beside it, recorded as a read; skills reach it through `codes.totp` with the approved need `stash.otp:<slug>`.

## Duplicate

`stash-duplicate` copies an entry with its sealed values, bindings, access and note into a new id and slug (`<slug>-2`, …), named "<name> copy", with a "Duplicated" history entry. Only the owner's session may duplicate, so an API token cannot copy a private entry and then loosen the copy's access.

## Import and export

`stash-import` takes a CSV export (see `csvimport`): each row becomes one login bound to its site, with its one-time codes when the export has a TOTP seed, open as `ask`. One transaction; slugs are made unique with `-2`, `-3`, …

`stash-export` writes all logins with their passwords as a CSV that `stash-import` and other password managers read. It needs the owner's own session, signed in recently, and is noted in the history of each login. Passkeys cannot leave; the answer counts them. Deleted entries, cards, keys and Popcan's own entries are not in it.

Limits: 10 000 entries, 16 KiB per value, 32 fields, 32 site and app bindings (`"com.pkg"` or `"com.pkg@<user>"`). Lists are sorted by name (case-insensitive), then id, with keyset cursors.

## Passkeys

`passkeys.go` makes Popcan the WebAuthn authenticator for the device (`device/docs/PROTOCOL.md`). A row of `stash_passkeys` holds, sealed, the ES256 private key (PKCS#8), the credential id, relying party, user handle and name; none of it is ever logged. `CreatePasskey` generates the key for a registration whose `pubKeyCredParams` offers ES256, refusing `excludeCredentials` the server already holds, and returns the attestation (`none`), authenticator data and SPKI public key. `SignPasskey` finds the credential for the request's relying party — a foreign `rpId` or an unknown credential is `ErrNotFound`, never a signature — then in one transaction builds the authenticator data, signs `authenticatorData ‖ clientDataHash` and records the use in the history. The sign counter is always zero, which WebAuthn defines as an authenticator that does not count, so an entry restored from an older copy keeps working; using a passkey is not an edit of its entry. The last use is kept in milliseconds. An older passkey of the same account and site is kept and marked `older`, then `replaced` once the newer one has signed; Popcan removes one by itself in a single case: `ForgetPasskey` takes a new one back, marks and the login made for it included, when the app never got it. A login whose apps all name a profile offers its passkeys there only: `Passkeys` lists the profiles, `SignPasskey` checks the one of the request, and excludes and marks look inside the same profiles (DECISIONS 320). When the site names no credential, the newest unmarked one signs, and passkeys of different accounts are refused. `Passkeys` lists the credentials' metadata for `passkeys.sync` without any key. Removing a login that has passkeys fires `OnPasskeyChange` so the device's offered set is synced again. The owner's approval for each create and sign-in is enforced by `internal/passkeys`, not here.

## Autofill (DECISIONS 166)

`autofill.go` serves `internal/autofill`, the server half of the device autofill protocol. `AutofillRecords` lists the
logins with their site and app bindings, without opening any sealed value; the list is bounded
(2000, most recently updated first). Each app binding carries the signing certificate remembered for it: the owner's
binding stores only a package name (`"com.pkg"` or `"com.pkg@<user>"`), so the certificate is empty until the first
confirmed fill. `AutofillBindCert` writes the certificate (base64url SHA-256) for a binding that has none, into
`stash_app_certs` (keyed by entry and binding target) with `INSERT ... ON CONFLICT DO NOTHING`, so a certificate once
bound is never silently rebound — a repackaged app with a different certificate can never take over an entry.
`AutofillReveal` resolves what the form has fields for (`AutofillWant`), of user name, password and code, for everyone who uses the
phone at that moment and notes in the history under each of them what of it went to the phone (`give`, `used` names every part); `AutofillDone` turns that into a
use once the phone filled it in, or says that it did not; an entry that is not open to all
of them (`Open`), or not for use in that app and profile any more, is `ErrClosed`. It never returns anything but the value to fill. `AutofillFilled` hands the
passwords sent lately to the mask after a restart. The matching itself lives in `internal/autofill`.

`AutofillSave` (`autofill_save.go`) keeps a login the owner typed on the phone (DECISIONS 523): a new one with access `ask`, bound to
one app with its certificate or to one site, or the new password of one that is there, whose name, access and bindings stay and whose
earlier password goes to the earlier values. `AutofillHolds` says which of some logins has a password already, without giving any out.
A password that looks like a reference is kept as it is typed.

## Sign-ins

`signin.go` serves `internal/signin` (DECISIONS 138). `Bound` lists the entries bound to exactly one app or site without values, `SaveSignIn` stores an answered request in the transaction that closes it, and `Part` opens one value for the server to type: only `internal/signin` may call it. Answers that came through a client never change an entry with another password, and what the owner typed never goes into an entry a client made: it gets an entry of its own. A typed value beginning with `env:` or `file:` is stored as it is, never as a reference. `Typed` notes the use in the history. `SealFor` and `OpenFor` seal bytes kept outside Stash under its key, bound to an id.

## Slots (DECISIONS 150)

A slot (`stash_slots`, `slots.go`) is a place a skill declared: a key, a kind (`account`, `secret`, `card`), fields, apps and sites, and the id of the entry that fills it. `SyncSlots` makes the table match the approved skills. The skills that use a slot already decide its kind and title; a newcomer with another kind is left out. It never changes or deletes an entry, and a slot that is filled stays when no skill declares it any more. A new slot is linked by itself only when exactly one entry that is not `me` is bound to its place, and never for a card. `stash-slots` lists them without values; `stash-slot-link` is for the owner's session only.

An app of a login is `com.example.shop` for that app in every Android profile, `com.example.shop@10` for the profile 10 alone and `com.example.shop@0` for the main profile alone. Autofill, passkeys, sign-ins, slots and the codes a run asks for in a profile follow it. A login whose apps are all for certain profiles belongs to these profiles alone, with its sites; `bound` (`bound.go`) decides for every one of these ways, the main profile included. A sign-in in another profile goes on as if its slot did not exist, so the slot keeps its login.

`ForgetProfile` takes a removed profile out of every login, also deleted and joined ones, with its slots and remembered certificates; the login stays. One that was for this profile alone also leaves the slots it fills and is `unplaced` (DECISIONS 356): no skill, agent, autofill, sign-in or passkey uses it, in no profile, until the owner chooses an app for it. The owner sees, copies and reveals everything as before. An edit that takes the last app off does the same when the login was for certain profiles alone or has no site either; an edit without an app changes nothing about it, and only the owner ends it.
