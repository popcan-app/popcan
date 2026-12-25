# mcpservices

MCP services of the owner: each has an address `/mcp/<name>`, a closed list of tools, limits, and one key per program (DECISIONS 277). There is an API and no page in the panel yet.

## Contract

- **Keys** start with `pck_`. Only the hash is kept and the key is shown once. A key opens its own service and nothing else: `auth` does not know the prefix, so it is nobody on `/mcp`, in the REST API and at other services, and API tokens and the owner's session are nobody here. A key that is not used for `access.tokenMaxDays` ends. A wrong key, a missing service and one that is switched off give the same 401.
- **Tools** are approved skill functions or ready tools of `internal/toolbox` (calendar, contacts, Wallet, and searching, reading and sending mail), both with optional `fixed` arguments, which the program neither sees nor sets. At most 32 per service, 50 services, 20 keys each.
- **Rights** are accepted for each service. `POST` and `PUT` answer 409 with the code `rights` and the list of what is new. A `PUT` without `rights` keeps what was accepted, so only new rights ask again. A tool whose function changed stays on the list, is shown as `waiting` with `new`, and answers that it waits for the owner.
- **Limits** are 60 calls a minute, 2000 a day and 20 sent messages a day unless the owner sets others. They hold for all keys of a service together. Past the last one the owner is asked for every message.
- **The owner is asked** each time a function pays, deletes or signs in, also when approvals are automatic. Codes, notifications and the shell cannot be on a list (`skills.NeverOutside`).
- `readsAndSends` says that a service reads text of others and can send. It is a warning and stops nothing.
- Only the owner's own session changes or reads services.
- Removing a key or a service, or taking a tool off, also stops runs of it that wait for the owner.

## Services from code

`files.go` keeps a service for every skill in `services/<name>/` (DECISIONS 291). The columns `module` and `check_*` of `mcp_services` are its own.

- `Sync` runs after every approval, landing and deletion and once at the start. A service gets its address with the first approved tool. Title, description, tools and rights follow the approved code. What waits for the owner stays as it was approved.
- `PUT` changes only `enabled` and `limits`; a list of tools and `DELETE` are answered with 409. The service and its keys go when the skill is deleted; one whose code cannot be read keeps them.
- `CheckDue` calls the tool the code names in `check`, once a day while the service is on. `check` in the API holds the last outcome.
- `failure` turns the kind of a failure into words a program can act on.

The calls themselves are in `internal/closedlist`, the endpoint in `internal/mcp/service.go`.
