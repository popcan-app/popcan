# page

Keyset pagination for list endpoints (MOD-13): `Cursor` is a position (a sort key such as a timestamp plus a record id) encoded as `<base36>.<id>`; `Parse` accepts the empty string as the start and rejects anything malformed or longer than 128 bytes. `Limit` clamps a requested page size to 1–200 (default 50). Pure; no I/O.
