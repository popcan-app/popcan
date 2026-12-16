# config

The only settings read from the environment: `POPCAN_DATA` (data directory, default `/var/lib/popcan`, made absolute) and `POPCAN_LISTEN` (listen address, default `:8080`). Everything else lives in the database and is edited in the panel (`internal/settings`). `Load` takes the environment as a function, so it is pure.
