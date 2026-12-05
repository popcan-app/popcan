# vault

Stash (section id `vault`): logins, one-time-code seeds, passkey notes, API keys, variables, personas and cards that agents and skills use. Stored in `stash_entries` with a change history in `stash_history` (the newest 100 changes per entry are kept).

## Encryption at rest

Every value (the value, a card's CVC, persona fields) is sealed as one JSON blob with XChaCha20-Poly1305 under a 32-byte key in `$POPCAN_DATA/stash.key`. The key file is created with mode 0600 the first time a value is sealed or opened (not at `popcan openapi`, which builds the app against a temporary directory), and is never written to the database or a backup that leaves the server unencrypted. The entry id is bound as associated data, so a sealed blob copied to another row does not open. Names, slugs, usernames, notes, bindings and card display data (brand, last four digits, holder, expiry, pay rules) stay plain so the list and detail views work without the key. Losing `stash.key` makes every value unreadable; backups include it (see `internal/backup`).

## References

A value may be a reference instead: `env:NAME` (an environment variable of the server process) or `file:/absolute/path` (at most 64 KiB, trailing newline trimmed). References are resolved only when a value is used or revealed; the reference itself is shown in the panel.

## Access

- Lists and `stash-get` never carry values; secret persona fields are blanked.
- `stash-reveal` and `stash-otp` need the owner's own session, signed in within `stash.revealMinutes` (default 10); otherwise 428 (sign in again) or 403 for API tokens. Each reveal is recorded in the history.
- API tokens with `stash.write` may create and change entries (an agent saving a login after a sign-up); only the owner imports.
- `Resolve(ctx, slug, actor)` is the in-process way for skills and agents to read a value (OTP entries yield the current code); every read is recorded. Who may read (`meta.readers`) is stored for the agent platform to enforce.

## Import

`stash-import` takes a CSV export (see `csvimport`): each login becomes a `password` entry bound to its site, plus an `otp` entry when the export has a TOTP seed. One transaction; slugs are made unique with `-2`, `-3`, …

Limits: 10 000 entries, 16 KiB per value, 32 fields, 32 bindings of each kind. Lists are sorted by name (case-insensitive), then id, with keyset cursors.
