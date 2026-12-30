# config

The only settings read from the environment: `POPCAN_DATA` (data directory, default `/var/lib/popcan`, made absolute), `POPCAN_LISTEN` (listen address, default `:8080`) and `POPCAN_APP_LINK` (`on`, as without it; `no-statistics`: news, achievements and support, but no statistics, whatever the switch in the panel says; or `off`: nothing of popcan.app; any other value is an error, so that a typo never leaves it on unseen). Published pages are served on the same address one port up, so `:8081` (`PagesListen`, DECISIONS 273), the pages of server apps two ports up, `:8082` (`AppsListen`), while that part is on. Everything else lives in the database and is edited in the panel (`internal/settings`). `Load` takes the environment as a function, so it is pure.

`ReadAppPorts` reads what `popcan-server` says about the ports of server apps (`FirstAppPort` to `LastAppPort`): open, closed, or taken with the number that something else uses. Without the file they count as open.
