# admin

Owner administration behind the Settings page: signed-in browsers, API tokens, version facts, host checks, export and reset.

- Sessions are listed with a 16-hex prefix of the token hash as their id (never the token or the full hash), the current session first, then newest first; at most 200. The current session cannot be revoked here (sign out instead); "sign out everywhere else" keeps it.
- Tokens are listed without values, newest first, scopes sorted; at most 200.
- `Doctor` runs `internal/doctor` against the injected probe; a nil probe yields no checks.
- `Export` writes a gzip tar with `popcan.db` and `manifest.json`. The database is a `VACUUM INTO` copy scrubbed of sessions, setup links, API tokens, passkeys, the password hash and every secret setting, then vacuumed so the removed pages are gone. Stash values stay sealed and the Stash key is not included, so they cannot be read from an export; backups are the way to move secrets. Device data is not included. The archive is built in a temporary file under the data directory first, so a failure is an error, not a truncated download.
- `Reset` needs the word `reset`; it deletes every row of every table except the migration table in one transaction (foreign keys deferred) and then runs the `OnReset` hooks (the app forgets cached settings, deletes the Stash key and prints a new setup link). Backup archives on disk are kept.
- API: sessions, tokens, export and reset are owner-only; export and reset also need a recent sign-in (`428`); about and doctor need `settings.read`.

- `system-licences` lists the licence of Popcan and every Go module built into the binary (from the build info, at most 500); `agent-forget` deletes every agent chat that is not running, the built-in agent's data stores and every skill run's artifacts (steps, logs, results and the files skills keep between runs), with a recent sign-in like reset.
