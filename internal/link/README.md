# link

The light link to popcan.app: news, achievements and support amounts, read from the signed documents of `github.com/popcan-app/contracts/bundle`.

- `Refresh` fetches the content bundle (`GET /v2/bundle`) and, when an identity is wired and achievements are on, this ID's state (`GET /v2/ids/{id}/state`, a signed request). Each document is opened with `bundle.OpenBundle`/`OpenState` against the pinned root key: certificate chain, purpose, validity, kind, signature, canonical JSON and `Validate`. Anything else is refused (`ErrDocument`) and the stored copy stays.
- Rollback: a bundle with a lower `version`, or a state with a lower `revision` for the same ID, is refused (`ErrRollback`). Equal versions replace the stored copy.
- Switches: `link.enabled` is the master switch; `link.news` and `link.achievements` gate their views. While a view is off it returns `off: true` with no items, and `Refresh` does nothing (no request leaves the server) when both are off. Support follows the master switch.
- No root key pinned (`Options.Root` empty, the case until the portal publishes one): `Refresh` returns `ErrUnpinned` and every view is empty; nothing is fetched.
- No identity (`Options.Identity` nil or `ErrNoIdentity`): the catalog is shown without progress, unlocks or rarity, and the state is never requested.
- Storage: the raw envelopes in `link_documents` (one row per kind), re-opened on start; read news ids in `link_news_read` (pruned after a year, at most 1000 listed).
- Views are deterministic: news pinned first, then newest first, then by id, at most `MaxNews` (50), filtered by publish/expiry time and the `stable` channel; achievements by category, series, tier, slug, with retired ones dropped unless unlocked and hidden ones without text unless unlocked; support regions by region and currency. Texts fall back to English.
- Points per tier (bronze 10, silver 25, gold 50, platinum 100) are a display rule of this server; the contract has no points.
- Logs carry only an error code, never document content or the ID.

Fetching is the `Fetcher` interface; `portal` implements it over HTTPS.
