# secrets/stash

`secrets.Store` over the owner's Stash (`internal/vault`): a credential entered in Mail or Numbers becomes a Stash entry (kind `password` with the username, or `key`), sealed with XChaCha20-Poly1305 under `stash.key` like every Stash value, created by "you". The owner sees, renames, rotates and reveals it in Stash; a value may also be an `env:` or `file:` reference. Every `Value` is a Stash `Resolve` recorded in the entry's history as a read by a task with the reader's name (`Mail`, `Numbers`). Deleting the feature's account deletes the entry.
