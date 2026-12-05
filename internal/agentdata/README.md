# agentdata

Databases that skills, tasks and agents keep (the Agent data page). Each owner (`skill:<slug>`, `task:<id>`, `agent:memory`) has a folder of SQLite files under `$POPCAN_DATA/agentdata/<kind>/<id>/<file>.db` (file names `[a-z0-9_]`, ≤ 40).

- Statements, the authorizer, result caps and the schema readers are `internal/sqlview`, shared with the Apps data page.
- Every file is opened on one dedicated connection with an SQLite authorizer installed, so every statement is checked when it is compiled. Three modes: `ModeRead` (select only), `ModeData` (also insert, update, delete) and `ModeWrite` (also create, alter and drop tables, indexes, views and triggers). In every mode `ATTACH`, `DETACH`, transactions, `VACUUM`, `load_extension`, virtual tables and pragmas other than the schema readers (`table_info`, `index_list`, …) are refused (`ErrDenied`); attached databases are also limited to 0.
- Limits: 64 MiB per owner (also enforced by `max_page_count`), 16 files per owner, 32 open files (least recently used closed first), statements ≤ 100 kB with ≤ 100 arguments, 5 s per statement, results ≤ 1000 rows and ≤ 4 MiB with cells cut at 64 KiB; blobs are returned as `{"$blob": size}`.
- `KVSet/KVGet/KVDelete/KVList` keep JSON values (≤ 64 KiB each, ≤ 256 KiB per owner) in the `kv` table of the `kv` file, or the `memory` table of the `memory` file for the agent; every entry records who wrote it and when.
- `Tables`, `Rows` and `Owners` back the browse view; `Rows` accepts only table names that exist. `Reset` deletes an owner's files.
- Errors carry no SQL, values or names.
- Policies (`agentdata_policies`, set by the owner only): `ownerWrites` off makes every statement of that owner read-only, `ownerSchema` off allows data changes but no schema changes; the cap applies inside `Exec` and `Query`, whatever mode the caller asked for. The KV table is still created when missing. `othersRead` is stored for when skills may read other owners' data; no such path exists yet.

## API

`data.read`: `agentdata-owners`, `agentdata-tables`, `agentdata-rows`, `agentdata-query` (always `ModeRead`, so the SQL view can never change anything), `agentdata-policy`. `data.write` and the owner's session: `agentdata-policy-set`, `agentdata-reset`.
