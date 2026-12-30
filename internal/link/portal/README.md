# portal

HTTP implementation of `link.Fetcher`.

- The portal setting must be an origin (`link.Origin`): `https://host[:port]` with no path, query, fragment or user info; plain `http` only for loopback and `*.test` hosts (tests). Anything else is `ErrOrigin` and no request is made.
- Redirects are never followed. Documents are capped at `bundle.MaxEnvelope` (4 MiB, `ErrTooLarge`), exports at `export.MaxDocument`, edge answers at `ingest.MaxAnswer`.
- Answers: `200` returns the bytes; `304` (bundle with `since`) and `404` (no state or export yet) return no bytes and no error; `429`/`503` are `*link.Busy` with the larger of the answer's `retryAfter` and a numeric `Retry-After` (capped); `409` is `link.ErrMerged`, `410` `link.ErrDeleted`; a redirect, an HTML page and a `404` for the bundle are `link.ErrNoService`; anything else `ErrStatus`. Writes (delete, export request, merge) need `202` with a valid `ingest` answer.
- Signing: state reads and the delete and export requests with `sign.SignRequest` (over the exact body), export reads with `export.SignRead`, merges with `sign.SignMerge` by both IDs. The bundle request and asset downloads are anonymous.
- Statistics (`Batch`, `EraseStatistics`) return the answer itself (`ingest.Answer`), since the caller acts on each kind. An answer of something in between, without the words of the contract, is heard only as busy or unavailable. The request has no header beside those of the signature.
- Letters to support (`Letter`) and the box with the answers (`Box`, at most `tickets.MaxBox`) return the answer itself too. They are signed with `tickets.SignLetter` and `tickets.SignRead`. A `404` is an answer: there is no box.
- Assets: only `https` URLs without user info; the signed size must be at most the caller's limit; the body is read up to that size and must match the size and SHA-256 exactly (`ErrAsset`, which matches `link.ErrDocument`).
- 30 s client timeout. Errors never wrap transport errors.
