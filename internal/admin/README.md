# admin

Owner administration behind the Settings page: signed-in browsers, API tokens, version facts, host checks, export and reset.

- Sessions are listed with a 16-hex prefix of the token hash as their id (never the token or the full hash), the current session first, then newest first; at most 200. The current session cannot be revoked here (sign out instead); "sign out everywhere else" keeps it.
- Tokens are listed without values, newest first, scopes sorted; at most 200.
- `Doctor` runs `internal/doctor` against the injected probe; a nil probe yields no checks. `Options.Phone` adds the line `phone`, which says why the phone is not up.
- `Export` writes a gzip tar with `popcan.db` and `manifest.json`. The database is a `VACUUM INTO` copy scrubbed of sessions, setup links, API tokens, passkeys, recovery codes, help links, the password hash, every secret setting, the phone's certificate and network keys, VPN configurations, webhook addresses, the seed of the audit log's signature and what `reveal` blocks of widgets hide, then vacuumed so the removed pages are gone. Stash values stay sealed and the Stash key is not included, so they cannot be read from an export; backups are the way to move secrets. Device data is not included. The archive is built in a temporary file under the data directory first, so a failure is an error, not a truncated download.
- `columns_test.go` names every column that is called like a key, token, secret, seed or hash as kept, with the reason, or scrubbed; a new one fails the test until it is classed.
- `Reset` needs the word `reset`; it deletes every row of every table except the migration table in one transaction (foreign keys deferred) and then runs the `OnReset` hooks (the app forgets cached settings, deletes the Stash key and prints a new setup link). Backup archives on disk and their keys are kept.
- `Restart` ends Popcan through the hook of `SetRestart` when the host starts it again by itself and no backup or work on the phone goes on (`ErrNoRestart` is `unavailable`, `ErrBusy` is `busy`, both 409). `RestartState` also tells which runs and chats the last end stopped (DECISIONS 337). `About.versions` says since when Popcan and the phone run their versions.
- API: restart needs the owner's recent sign-in, its state the owner's session; sessions, tokens, export and reset are owner-only; export and reset also need a recent sign-in (`428`); about and doctor need `settings.read`.

- `system-licences` lists the licence of Popcan and every Go module built into the binary (from the build info, at most 500); `agent-forget` deletes every agent chat that is not running, the built-in agent's data stores and every skill run's artifacts (steps, logs, results and the files skills keep between runs), with a recent sign-in like reset.
