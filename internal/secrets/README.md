# secrets

The contract through which a feature keeps a credential it was given in the panel (a mailbox password, a provider's API secret, a webhook signing key) without storing it itself. Implementations: `stash` (the owner's Stash, sealed at rest; what `popcan server` uses) and `memory` (tests). The conformance suite is `secretstest`.

## What an implementation must do

- `Put(ctx, "", s)` creates a secret and returns its id; `Put(ctx, id, s)` replaces the value of an existing one (an empty `s.Value` keeps the value and changes only the name, username and note) and returns the same id. A missing id is `ErrNotFound`, an empty name or an empty value on create `ErrInvalid`.
- `Value(ctx, id, reader)` returns the current value; `reader` names who read it for the store's history. A missing id is `ErrNotFound`.
- `Delete(ctx, id)` removes it; deleting a missing id is not an error.
- `Private: true` on create asks the store to keep the value from every reader but the owner and the feature (`stash` sets every Stash reader to `never`); `memory` ignores it.
- `By` names who caused a create or replace (`you`, `agent`, `skill`, `task` or `mcp`, with an optional name of at most 120 bytes); empty means the owner. `stash` records it as the entry's author and in its history, so an agent's write never shows as the owner's. Any other kind is `ErrInvalid`.
- Values never appear in errors or logs (SEC-3). Safe for concurrent use.

Run the suite with `secretstest.Run(t, factory)`.
