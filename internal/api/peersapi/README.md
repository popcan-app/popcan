# peersapi

HTTP operations for server joins: list and forget joined servers, show and revoke sync tokens, approve or decline a
joining server after comparing its emoji, and join another server with its token.

`join-token-create`, `join-decide` and `join-start` need the owner's own session signed in within the reveal window
(`stash.revealMinutes`): a join gives the main server control of every device here, so an API token with
`servers.write` cannot start one, show a token or approve one. It can still list, forget servers and revoke tokens,
which only take access away. A role conflict (`peers.ErrRole`) answers 409, and so does an approval whose token
expired or whose joiner left.
