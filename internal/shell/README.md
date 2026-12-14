# shell

What the panel's window shell shows on every page: sidebar counts, the activity zone (live, queued and scheduled runs) and the status bar (server name, whether the phone is running, agents working, free disk in the data directory). Services contribute through `Registry.Add`; sources run in the order they were added, then live runs are sorted by id (MOD-14).

`Prefs` carries the panel's own settings (`appearance.*` but the look, `panel.*`, `server.timeZone`) so every page applies them without asking for the whole settings list.
