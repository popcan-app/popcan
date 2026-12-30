# Popcan

A virtual phone on your own server. Runs Android apps. Popcan runs one phone, built on Android 16, in a container on a machine of its own, shows it in a web panel and lets AI agents use it through MCP, skills and scripts.

On a machine of its own with a fresh Alpine 3.25, as root, or with [host/cloud-init.yaml](host/cloud-init.yaml) as its user data:

```sh
wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
sh popcan-main/host/setup.sh   # restarts once, then the setup link is in /var/log/popcan-setup.log
```

What a machine needs for one phone, measured: [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md) (minimum 1 vCPU, 2 GiB, 10 GB; recommended 2 vCPU, 4 GiB, 20 GB). [docs/INSTALL.md](docs/INSTALL.md) explains setup, updates, recovery and uninstall, also on a Mac. No other system is supported; [docs/ELSEWHERE.md](docs/ELSEWHERE.md) says what the containers need if you want to run them on one yourself.

Two parts are new and off at first: [apps on the server](docs/SERVER-APPS.md), programs such as notes or photos that run beside the phone, and [several servers](docs/SERVERS.md), which share the work of one Popcan. The second page also says what to do when the main server is lost.

Backups begin by themselves once the backup key is saved. [docs/INSTALL.md](docs/INSTALL.md#backups) says when they are made and what is in none.

Popcan sends popcan.app statistics about its use, never contents, people or addresses. They are on from the start, begin after 24 hours, and Settings → popcan.app shows every batch as it left, turns them off and deletes what was sent. [docs/INSTALL.md](docs/INSTALL.md#what-popcan-sends-to-popcanapp) says what is in them.

The address, the ports and the switch for everything that has to do with popcan.app (news, achievements, statistics and support) are in `/etc/conf.d/popcan`; everything else is set in the panel. `podman exec popcan popcan doctor` checks the machine (binder, Podman, cgroups, memory). Lost the password? `podman exec popcan popcan recover-link` prints a one-time link.

The sound of phone calls comes through UDP port 20000: open it in the firewall of a rented server. Set the public address in the SIP settings under Calls and messages, Numbers, when the panel is opened at another address than the one calls reach.

Development: `mise install`, `make check`, `make web && go run ./cmd/popcan server` with `POPCAN_DATA=./data`.

## Licence

Popcan is source available under the [PolyForm Shield License 1.0.0](LICENSE). You may use it for free, at home and at work, change it and share it, but not to provide a product that competes with Popcan, even a free one. The licence text governs. Versions published under Apache-2.0 before 2026-12-09 stay available under it.

Third-party parts keep their own licences; their notices are in [NOTICE](NOTICE). Contributions from outside need the agreement in [CLA.md](CLA.md); [CONTRIBUTING.md](CONTRIBUTING.md) says how.

## Trademarks

Popcan is an independent product. It is not affiliated with, endorsed by or sponsored by the companies named here. Android, Chromium, Gemini, Google and Google Play are trademarks of Google LLC. Claude and Claude Code are trademarks of Anthropic, PBC. OpenAI, ChatGPT and Codex are trademarks of OpenAI. GitHub and GitHub Copilot are trademarks of GitHub, Inc. Docker is a trademark of Docker, Inc. "WireGuard" and the "WireGuard" logo are registered trademarks of Jason A. Donenfeld. Other names belong to their owners.
