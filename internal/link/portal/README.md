# portal

HTTP implementation of `link.Fetcher`.

- The portal setting must be an origin: `https://host[:port]` with no path, query, fragment or user info; plain `http` only for loopback and `*.test` hosts (tests). Anything else is `ErrOrigin` and no request is made.
- Responses are capped at `bundle.MaxEnvelope` (4 MiB, `ErrTooLarge`); only `200` is accepted (`ErrStatus`). A `404` for a state means "no state yet" and returns no bytes and no error.
- State requests are signed with `sign.SignRequest` by the identity's signer; the bundle request is anonymous.
- 30 s client timeout. Errors never wrap transport errors.
