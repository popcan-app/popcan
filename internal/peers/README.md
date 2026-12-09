# peers

Joins Popcan servers with `contracts/join`. Each server has an Ed25519 endpoint key kept in the database. The main
server opens a TLS 1.3 listener (`link.joinListen`) only while a sync token or a pending join is live; both sides
present self-signed Ed25519 certificates and the joiner pins the token's main key, so the keys the join protocol binds
are the ones TLS authenticated. The owner compares four emoji (or the fingerprint) and approves on the main server;
both rosters live in the `servers` table.

`EndpointKey` returns a copy of the endpoint key for `link/iroh`, so the iroh endpoint ID is the key servers pair with.

`Sign` signs with the endpoint key; the audit export trailer uses it so the owner can check an export against the key nodes pair with.
