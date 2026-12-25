# Popcan

A virtual phone on your own server. Runs Android apps. Popcan runs one phone, built on Android 16, as a container on your Docker host, shows it in a web panel and lets AI agents use it through MCP, skills and scripts.

On a machine of its own with a fresh Alpine 3.25, as root, or with [host/cloud-init.yaml](host/cloud-init.yaml) as its user data:

```sh
wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
sh popcan-main/host/setup.sh   # restarts once, then the setup link is in /var/log/popcan-setup.log
```

On a Debian or Ubuntu server:

```bash
curl -fsSLO https://raw.githubusercontent.com/popcan-app/popcan/main/deploy/install.sh
sudo bash install.sh   # prints the one-time setup link
```

What a machine needs for one phone, measured: [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md) (minimum 1 vCPU, 2 GiB, 10 GB on Alpine or 20 GB on Ubuntu; recommended 2 vCPU, 4 GiB, 20 GB). [docs/INSTALL.md](docs/INSTALL.md) explains what it changes, the Docker Compose equivalent, upgrades and `install.sh uninstall`.

Configuration is two environment variables, `POPCAN_DATA` (default `/var/lib/popcan`; `/data` in the image) and `POPCAN_LISTEN` (default `:8080`; published pages get the port above it); everything else is set in the panel. `popcan doctor` checks the host (binder, Docker, cgroups, memory). Lost the password? `popcan recover-link` on the server prints a one-time link.

For phone calls, publish the UDP port of their sound too (`-p 20000:20000/udp`; the installer does it). Set the public address in the SIP settings of the Numbers page when the panel is opened at another address than the one calls reach.

To reach the panel from anywhere at a name under `cans.page` with its own certificate, publish port 443 too (`-p 443:443`), forward it to this host, create a popcan.app ID and switch on "Address under cans.page" in Settings → popcan.app link.

Development: `mise install`, `make check`, `make web && go run ./cmd/popcan` with `POPCAN_DATA=./data`.

## Licence

Popcan is source available under the [PolyForm Shield License 1.0.0](LICENSE). You may use it for free, at home and at work, change it and share it, but not to provide a product that competes with Popcan, even a free one. The licence text governs. Versions published under Apache-2.0 before 2026-12-09 stay available under it.

Third-party parts keep their own licences; their notices are in [NOTICE](NOTICE). Contributions from outside need the agreement in [CLA.md](CLA.md); [CONTRIBUTING.md](CONTRIBUTING.md) says how.

## Trademarks

Popcan is an independent product. It is not affiliated with, endorsed by or sponsored by the companies named here. Android, Chromium, Gemini, Google and Google Play are trademarks of Google LLC. Claude and Claude Code are trademarks of Anthropic, PBC. OpenAI, ChatGPT and Codex are trademarks of OpenAI. GitHub and GitHub Copilot are trademarks of GitHub, Inc. Docker is a trademark of Docker, Inc. "WireGuard" and the "WireGuard" logo are registered trademarks of Jason A. Donenfeld. Other names belong to their owners.
