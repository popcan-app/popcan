# sources

The git repositories packs come from.

Built so far is the contract alone: every call answers `errors.ErrUnsupported`.

- Private keys lie in the Stash; the tables `pack_sources` and `pack_forks` have their ids. `Source` and `Fork` show public keys only.
- `Options.Folder` is a cache and may be deleted.
