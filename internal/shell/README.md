# shell

What the panel's window shell shows on every page: sidebar counts, the activity zone (live, queued and scheduled runs) and the status bar (server name, devices running, agents working, free disk in the data directory). Services contribute through `Registry.Add`; sources run in the order they were added, then live runs are sorted by id (MOD-14).
