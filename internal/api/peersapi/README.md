# peersapi

HTTP operations for server joins: list and forget joined servers, show and revoke sync tokens, approve or decline a
joining server after comparing its emoji, and join another server with its token.

`join-token-create`, `join-decide` and `join-start` need the owner's own session signed in within the reveal window
(`stash.revealMinutes`): a join gives the main server control of every device here, so an API token with
`servers.write` cannot start one, show a token or approve one. It can still list, forget servers and revoke tokens,
which only take access away. A role conflict (`peers.ErrRole`) answers 409, and so does an approval whose token
expired or whose joiner left.

`servers-list` answers this server's ID (its Ed25519 public key in bech32m), the ID shortened for display and the same key in standard base64, next to the relay state and the joined servers. Only the public half ever leaves the server; rotating it is `servers-rotate-key`.

`servers-rotate-key` (`POST /api/v1/servers/rotate-key`, owner's recent sign-in) rotates the signing key through the
`Rotator` the composition root passes (DECISIONS 76): `done` with the joined servers that did not take the new key, or
`waiting` on a joined server until its main server pins it. 409 names unreachable joined servers in `errors[0].message`
(`body.force`); `force` rotates anyway. `servers-list` says `rotating` while a key waits and `keySince`.
