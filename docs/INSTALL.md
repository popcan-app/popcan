# Install

Popcan runs as one container next to the devices it starts on the same Docker host. These steps are tested end to end on a clean Ubuntu 24.04 VM (see [RELEASE.md](RELEASE.md)): install, open the panel, create a phone on `ghcr.io/popcan-app/device:16`, see its screen, uninstall.

## What the host needs

- Linux on amd64 or arm64 with Docker 24 or newer (the installer installs `docker.io` from the distribution on Debian and Ubuntu when Docker is missing).
- binder in the kernel: the `binder_linux` module (on Ubuntu from `linux-modules-extra-$(uname -r)`, which the installer adds) or a kernel built with binder. Without it Android cannot start; `popcan doctor` says so.
- Optional: `mac80211_hwsim` for the simulated Wi-Fi (devices fall back to Ethernet) and `nft_tproxy` for UDP routes.
- About 2 GiB of memory per running phone plus 450 MiB per extra display, and about 6 GiB of disk for the device image.

Nothing else on the host changes: devices run unprivileged with only the capabilities Android needs.

## One command

```bash
curl -fsSLO https://raw.githubusercontent.com/popcan-app/popcan/main/deploy/install.sh
sudo bash install.sh
```

Read the script first; it is short. It

1. installs Docker when it is missing,
2. loads `binder_linux` (`devices=binder,hwbinder,vndbinder`), `mac80211_hwsim` (`radios=0`) and `nft_tproxy`, and keeps them across reboots in `/etc/modules-load.d/popcan.conf` and `/etc/modprobe.d/popcan.conf`,
3. creates the data directory, owned by the image's non-root user (uid 65532),
4. starts the container `popcan` (restart policy `unless-stopped`) with the Docker socket, the data directory at `/data` and port 8080 published,
5. prints the one-time setup link with this host's address and runs `popcan doctor`,
6. pulls the device image in the background, so the first phone starts sooner.

Two variables change where it puts things; everything else is set in the panel:

| Variable        | Default           | Meaning                                                                  |
| --------------- | ----------------- | ------------------------------------------------------------------------ |
| `POPCAN_DATA`   | `/var/lib/popcan` | the host directory with the database, backups and files                  |
| `POPCAN_LISTEN` | `:8080`           | the host address the panel is published on, for example `127.0.0.1:8080` |

`POPCAN_TLS=1` also publishes port 443 for the relay with DDNS. `POPCAN_IMAGE` picks another image (a version tag such as `ghcr.io/popcan-app/popcan:0.1.0`, or a local build); the default is `ghcr.io/popcan-app/popcan:latest`.

Open the printed link within 24 hours, choose your name and password, then create a phone under Devices. The first one takes a few minutes while the device image finishes downloading.

The panel speaks plain HTTP. Across the internet, either listen on `127.0.0.1:8080` and use an SSH tunnel (`ssh -L 8080:127.0.0.1:8080 <host>`), put your own TLS reverse proxy in front, or switch on "Relay with DDNS" in Settings → popcan.app link for a name under `cans.page` with its own certificate (install with `POPCAN_TLS=1` and forward port 443 to this host). Passkeys need HTTPS.

## Upgrade

Run the installer again. It pulls the image, replaces the container and keeps the data directory; the server replaces each device's sidecar with the new image on its next start, without touching Android.

## The same with Docker Compose

```yaml
name: popcan
services:
  popcan:
    image: ghcr.io/popcan-app/popcan:latest
    restart: unless-stopped
    ports: ["8080:8080"]
    group_add: ["${DOCKER_GID:?set DOCKER_GID to the group of /var/run/docker.sock}"]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /var/lib/popcan:/data
```

Load the kernel modules as above, `sudo install -d -o 65532 -g 65532 -m 0700 /var/lib/popcan`, then `DOCKER_GID=$(stat -c %g /var/run/docker.sock) docker compose up -d` and `docker compose logs popcan` for the setup link.

## Day to day

- `docker exec popcan popcan doctor` checks the host again.
- `docker exec popcan popcan recover-link` prints a one-time link to set a new password.
- `docker logs popcan` shows the server log; it never contains screen content or secrets.
- Backups are made in the panel (Settings → Backups) into the data directory.

## Uninstall

```bash
sudo bash install.sh uninstall           # the server, device and agent containers; data stays
sudo bash install.sh uninstall --purge   # also every device's data, external agents with their sign-in, the data directory, the images and the module settings
```

The modules stay loaded until the next reboot.
