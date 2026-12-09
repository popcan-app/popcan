# Popcan

Android phones on your own server. Popcan runs Android 16 devices as containers on your Docker host, shows them in a web panel and lets AI agents use them through MCP, skills and scripts.

```bash
docker run -d --name popcan -p 8080:8080 \
  -v /var/run/docker.sock:/var/run/docker.sock -v popcan:/var/lib/popcan \
  ghcr.io/popcan-app/popcan
docker logs popcan   # prints the one-time setup link
```

Configuration is two environment variables, `POPCAN_DATA` (default `/var/lib/popcan`) and `POPCAN_LISTEN` (default `:8080`); everything else is set in the panel. `popcan doctor` checks the host (binder, Docker, cgroups, memory). Lost the password? `popcan recover-link` on the server prints a one-time link.

To reach the panel from anywhere at a name under `cans.page` with its own certificate, publish port 443 too (`-p 443:443`), forward it to this host, create a popcan.app ID and switch on "Relay with DDNS" in Settings → popcan.app link.

Development: `mise install`, `make check`, `make web && go run ./cmd/popcan` with `POPCAN_DATA=./data`.

Licensed under the [Apache License 2.0](LICENSE); third-party notices are in [NOTICE](NOTICE).
