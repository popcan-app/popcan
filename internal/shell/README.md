# shell

What the panel's window shell shows on every page: counts, the state of the phone, live, queued and scheduled runs, the latest chats and runs for the sidebar (`Tasks`, for the owner alone, put together in `internal/app/recent.go`), the server's name, agents working, and the disk of the data directory with `LowSpace` once it is fuller than `retention.diskPercent`. Services contribute through `Registry.Add`; sources run in the order they were added, then live runs are sorted by id (MOD-14).

`Alerts` are the owner's recent visual alerts (calls, alarms and important notifications of the last two minutes, while `a11y.visualAlerts` is on), and `Helper` is `view` or `control` while a helper watches through `internal/help`.

`Prefs` carries the panel's own settings (`appearance.*` but the look, `panel.*`, `server.timeZone`) so every page applies them without asking for the whole settings list.
