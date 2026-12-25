# serverlog

What Popcan logs about its own work, kept for the owner's Server log page (DECISIONS 337).

- `Handler` stands before the handler that writes to the standard error output and keeps every line from `info` on in `$POPCAN_DATA/logs/server.log`, one JSON object a line, mode 0600. At 4 MiB the file becomes `server.1.log` and the one before it goes, so at most 8 MiB are kept. Lines are numbered on across restarts, and a line that was cut off is left out.
- Logs carry no content and no secrets by rule (SEC-3). As a second wall every line passes `redact` before it is written: attributes with a name like token or password, Popcan's own tokens and backup keys, the usual forms of others' keys, the user, query and fragment of an address, and long runs of mixed letters and digits become `[hidden]` or go. `SetHide` adds the values Popcan itself typed on the phone. A line is one line of at most 1000 characters.
- `from` is what stands before the first `: ` of a message, as in `tunnel: the helper ended`, else `server`.
- The one-time setup link goes to the standard output only and is never in this log.
- Backups and exports do not hold the log, and a restore leaves it as it is.

API, for the owner's own session alone: `system-log` (search, problems only, pages of at most 200, newest first) and `system-log-file` (all of it as text).
