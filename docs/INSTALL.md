# Install

Popcan runs as one container next to the phone it starts on the same host. The way that stays is a machine of its own with Alpine 3.25; the installer for other systems below still works.

## What the phone's container protects

**Give Popcan a machine that does nothing else.** A rented server or a virtual machine of its own is enough.

The phone is Android in a container, and a container is no wall against an Android that was broken into. All its processes share the kernel of the host, and Android needs more of that kernel than most containers do: binder, its own network rules and many capabilities, `SYS_ADMIN` among them. The container is not a privileged one, and apps see none of the host's files while everything works as it should. But an app or a web page that finds a hole in Android and then a way out of the container is on the host, with everything that is there.

So keep nothing beside Popcan that you would not give to the phone's worst app: no other services, no files of your own, no keys to other machines. In a virtual machine such an attacker still has the wall of the virtual machine ahead. Install the updates of the host's kernel and of the phone, and install apps only from places you trust.

## A machine of its own: Alpine 3.25

Take a fresh server or virtual machine with Alpine 3.25 and nothing else on it, best from Alpine's cloud image named `cloudinit-metal`. It needs 2 GiB of memory (4 recommended) and 20 GB of disk.

- **With cloud-init:** give [host/cloud-init.yaml](../host/cloud-init.yaml) as user data when you create the machine. The panel then listens on the machine itself only; on your computer run `ssh -L 8080:127.0.0.1:8080 alpine@<address>`, leave it running and open the setup link. For a machine in your own network, leave out the line with `LISTEN`.
- **By hand**, as root:

  ```sh
  wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
  sh popcan-main/host/setup.sh
  ```

One run sets everything up. The machine restarts once by itself, because Android needs an option of the kernel that is off in Alpine. About two minutes later, on a fast connection, the server's setup link is on the machine's console and in `/var/log/popcan-setup.log`, which only root can read. Open it within 24 hours; `podman exec popcan popcan setup-link` prints a new one.

The address of the panel, the ports, the data directory and the image are in `/etc/conf.d/popcan`. Set up by hand, the panel is open to every network of the machine: on a server with a public address, set `LISTEN=127.0.0.1:8080` and go through an SSH tunnel until you have [another way in](ACCESS.md). After a change, and for every update, run `popcan-server`; the data stays. `setup.sh` from a newer copy brings the system's part up to date. What each file does is in [host/README.md](../host/README.md).

**On a Mac with Apple silicon** the same machine runs in [Lima](https://lima-vm.io) 2 or newer:

```sh
limactl start --yes --name=popcan https://raw.githubusercontent.com/popcan-app/popcan/main/host/lima.yaml
limactl shell popcan sudo cat /var/log/popcan-setup.log
```

Open the link with `localhost` in place of the address in it. The ports 8080, 8081 and 20000 (UDP) are forwarded to the Mac, and Podman's socket to `~/.lima/popcan/sock/docker.sock`. The virtual machine sees no folder of the Mac.

**Moving here from another server:** make a backup there and save its key ([Day to day](#day-to-day)). Here, create an owner, put the file `popcan-<id>.tar.gz.pcbk` into `/var/lib/popcan/backups` as `<id>.tar.gz` (make the folder if there is none yet), run `popcan-server`, and restore it in the panel with the saved key. Then run `podman restart popcan`. The phone does not move with it.

## Other systems

These steps are tested end to end on a clean Alpine Linux 3.24 (`linux-lts`) VM and Ubuntu 24.04 VM (see [RELEASE.md](RELEASE.md)): install, open the panel, start the phone on `ghcr.io/popcan-app/device:16`, see its screen, uninstall.

## What the host needs

- Linux on amd64 or arm64 with Docker 24+ or Podman 5+ (on Alpine Linux, the installer sets up lightweight Podman with a Docker-compatible socket at `/var/run/docker.sock` by default; on Debian and Ubuntu, it installs `docker.io` unless `POPCAN_ENGINE=podman` is set).
- binder in the kernel: built-in `CONFIG_ANDROID_BINDER_IPC=y` / `CONFIG_ANDROID_BINDERFS=y` (present in Alpine's `linux-lts`, which the installer switches to if running `linux-virt`) or the `binder_linux` module (on Ubuntu from `linux-modules-extra-$(uname -r)`, which the installer adds; on Debian 13 in the standard kernel, but not in the cloud kernel, see [Debian 13](#debian-13)). Without binder Android cannot start; `popcan doctor` says so.
- cgroup v2 unified hierarchy (`rc_cgroup_mode="unified"` on Alpine OpenRC), PSI (`/proc/pressure`; `psi=1` on Alpine `linux-lts`, enabled automatically by `install.sh`), and `nft_tproxy` for UDP routes.
- At least 2 GiB of RAM for one phone, 4 GiB recommended; at least 10 GB of disk on Alpine and 20 GB on Ubuntu, 20 GB recommended. Extra active displays need more memory, not measured yet. The measurements behind these numbers are in [REQUIREMENTS.md](REQUIREMENTS.md).

Nothing else on the host changes: the phone runs unprivileged with only the capabilities Android needs. That is [no wall against a broken-in Android](#what-the-phones-container-protects).

The host's processor decides which apps the phone takes. Many apps bring code for both kinds or none at all. On an amd64 host the phone refuses an app that ships native code for ARM only, because the image holds no translation from ARM; on an arm64 host it refuses one that ships only x86 code.

## Debian 13

The phone needs Debian's standard kernel. `uname -r` with `cloud` in it is the cloud kernel, which has no binder; most cloud images start with it. Install the standard one, remove the cloud one (GRUB would go on starting it) and reboot before running the installer:

```bash
sudo apt-get update
sudo apt-get install linux-image-$(dpkg --print-architecture)
sudo apt-get purge 'linux-image-cloud-*' 'linux-image-*-cloud-*'
sudo reboot
```

`apt-get` asks whether to remove the running kernel; that is safe once the standard one is installed. The newer kernel from `trixie-backports` works the same way.

Debian's binder has no binderfs, so the whole host shares one: Popcan runs one phone there and refuses to start it while another phone container, of a second Popcan for example, runs on the same Docker. Other software that uses `/dev/binder` on the host, such as Waydroid, cannot run at the same time. If `binder_linux` was loaded before the first install without `hwbinder` and `vndbinder`, the installer asks for a reboot, since the module cannot be unloaded.

## Users of the host

Treat every login on the host as able to control the phone if its uid and gid are 1000, which the first user of Debian and Ubuntu usually has: Android's system processes run under the same numbers, and the kernel lets that user into them, with any binder. Users in the `docker` group are root on the host anyway. Do not give such an account to somebody who may not use the phone.

## One command

```bash
curl -fsSLO https://raw.githubusercontent.com/popcan-app/popcan/main/deploy/install.sh
sudo sh install.sh
```

Read the script first; it is short. It

1. configures a container engine when `/var/run/docker.sock` is not already active (Podman on Alpine with OpenRC `cgroups` unified mode and `netavark`, or Docker/Podman on Debian and Ubuntu; Podman runs with `runc` where AppArmor is on, as on Debian and Ubuntu, and with `crun` elsewhere),
2. ensures binder is active (loads `binder_linux`, mounts `/dev/binderfs` or, on a kernel without binderfs, makes the phone's devices in `/dev/popcan-binder` at every boot) along with `loop`, `tun`, `fuse`, `nf_tables`, `nft_masq` and `nft_tproxy`, and configures kernel `psi=1` on Alpine `linux-lts`,
3. enables `zram` compressed swap (`POPCAN_ZRAM=auto`, skipped automatically if `zram` or `zswap` compression is already active) and optional SSD/NVMe swapfile (`POPCAN_SWAPFILE`, skipped automatically on rotational HDDs),
4. caps every log on the host to under 10 MB in total (the container engine's defaults, journald or busybox `syslogd`, the server's and the phone's containers, and an hourly job, `popcan-logs`, that holds `/var/log` to 2 MiB and empties files untouched for 3 days; the arithmetic is in [deploy/README.md](../deploy/README.md)) and installs a daily job (`popcan-clean`) that prunes images without a name and old temporary files; the images Popcan runs have one and stay,
5. keeps the kernel's log of this boot and the one before in `/var/log/popcan` (systemd hosts),
6. creates the data directory owned by the image's non-root user (uid 65532), gives that user the files in it that another one owns, starts the `popcan` server container without capabilities on a read-only root, prints the setup link (using multi-provider route and interface fallbacks in `detect_host_ip`), runs `popcan doctor`, and pulls the device image and the image skills run in (`ghcr.io/popcan-app/agents`) in the background. On Podman with systemd it adds `popcan-server.service`, which starts the server at boot; `systemctl disable popcan-server` keeps it off.

Two variables change where it puts things; everything else is set in the panel:

| Variable               | Default                    | Meaning                                                                                                   |
| ---------------------- | -------------------------- | --------------------------------------------------------------------------------------------------------- |
| `POPCAN_DATA`          | `/var/lib/popcan`          | the host directory with the database, backups and files                                                   |
| `POPCAN_LISTEN`        | `:8080`                    | the host address the panel is published on, for example `127.0.0.1:8080`                                  |
| `POPCAN_ENGINE`        | `auto`                     | `auto`, `podman` or `docker` when no active container socket exists yet                                   |
| `POPCAN_ZRAM`          | `auto`                     | `auto` (enables `zram` unless `zram` or `zswap` is already active), `1` to force, `0` to disable          |
| `POPCAN_ZRAM_PERCENT`  | `150`                      | size of `/dev/zram0` (zstd) as a percentage of total RAM; it holds compressed pages, so it can exceed RAM |
| `POPCAN_SWAPFILE`      | `0`                        | `0` (off), `auto` (2 GiB when RAM &lt; 6 GiB and free SSD &gt; 8 GiB), or size like `2G` / `2048M`        |
| `POPCAN_SWAPFILE_PATH` | `/var/lib/popcan-swapfile` | path for the optional disk swapfile (skipped on rotational HDDs unless `POPCAN_SWAPFILE_FORCE=1`)         |

These go to `/etc/popcan-memory.conf`, which `popcan-memory` reads at every boot; edit it and run `popcan-memory start` again (or reboot) to change them later. The same file holds `POPCAN_SWAPPINESS` (`auto`: 180 while zram is the only swap, 100 when a disk swap is on as well, the kernel's own value without zram; or a number) and `POPCAN_PAGE_CLUSTER` (`0`, read one page at a time from zram). Running the installer again writes the file anew from its own settings, but keeps the `POPCAN_SWAPPINESS` and `POPCAN_PAGE_CLUSTER` already there; a swappiness that is neither `auto` nor a number is reported by `popcan-memory` and taken as `auto`.

`POPCAN_TLS=0` closes port 443 of a server that published it before; nothing listens there any more. `POPCAN_IMAGE` picks another image (a version tag such as `ghcr.io/popcan-app/popcan:0.1.0`, or a local build). Without it a new install takes `ghcr.io/popcan-app/popcan:latest` or, until the first release exists, `ghcr.io/popcan-app/popcan:main`, the newest state of development, and says so; an install that is there keeps the image it runs. One that started on `main` stays on it until you name another.

Open the printed link within 24 hours, choose your name and password, then start the phone on the Phone page. The first start takes a few minutes while the device image finishes downloading.

The panel speaks plain HTTP. Across the internet, use an SSH tunnel (listen on `127.0.0.1:8080`, then `ssh -L 8080:127.0.0.1:8080 <host>`), a VPN, a Cloudflare tunnel or your own domain with TLS. Passkeys need HTTPS. [ACCESS.md](ACCESS.md) has the setup for Caddy, nginx and a tunnel, the check of it, and how to connect claude.ai.

Popcan asks popcan.app for news, and for achievements while the server has a popcan.app ID. The request carries nothing about the server: no number of the installation, no version and no count. To turn all of it off, set `APP_LINK=off` in `/etc/conf.d/popcan` and run `popcan-server`; a container started in another way takes the environment variable `POPCAN_APP_LINK=off`. The panel has no switch for it.

The installer publishes a second port, 8081, on the same address as the panel. It is for published pages only: it never accepts a session and answers 404 to everything but the links you made. `sudo sh install.sh install --pages-port 9001` publishes it as another port, `--pages-port off` closes it; later runs remember that. A server from before gets it with its next upgrade.

## Upgrade

Run the installer again. It takes the panel's address, the data directory and the image from the server that is here and says what it kept; `POPCAN_LISTEN`, `POPCAN_DATA` and `POPCAN_IMAGE` still win. It stops before it changes anything when it cannot read them, for example when the panel is published on two addresses. After `uninstall` nothing remembers them: name them again if you had set them. It pulls the image, replaces the container and keeps the data directory; when the new container does not start, the old one runs again; the server replaces the phone's sidecar with the new image on its next start, without touching Android. Only a phone that was made for another boot of the host, whose binder numbers have moved since, is started again with its data.

A server from before 2026-12-14 could run several devices. After the upgrade it runs one phone with the settings of the oldest device, but Android on it starts empty: the old containers (`popcan-<id>`) and their data volumes (`popcan-<id>-data`) stay on the host, running ones included, until you stop and remove them.

## The same with Docker Compose

```yaml
name: popcan
services:
  popcan:
    image: ghcr.io/popcan-app/popcan:latest
    restart: unless-stopped
    ports: ["8080:8080", "8081:8081", "20000:20000/udp"]
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    read_only: true
    tmpfs: ["/tmp:rw,noexec,nosuid,nodev,size=64m"]
    group_add: ["${DOCKER_GID:?set DOCKER_GID to the group of /var/run/docker.sock}"]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /var/lib/popcan:/data
    logging:
      driver: json-file
      options: { max-size: 512k, max-file: "2" }
```

First run `sudo sh install.sh modules` with the installer from above: it loads the kernel modules now and at every boot, makes the phone's binder devices where the kernel has no binderfs (Debian), creates `/var/lib/popcan` for the server's user and, while no server runs, gives it files there that another user owns; it installs no engine and starts nothing. Without systemd, on a kernel without binderfs, run `/usr/local/sbin/popcan-binder` at every boot before the engine starts. Then `DOCKER_GID=$(stat -c %g /var/run/docker.sock) docker compose up -d` and `docker compose logs popcan` for the setup link.

On Alpine with Podman set up by the installer or by `host/setup.sh`, mount `/run/podman:/run/podman` instead of `/var/run/docker.sock:/var/run/docker.sock` and take the group from `/run/podman/podman.sock`. The symlink lives in `/run` and is recreated only after Podman has started the containers at boot, so a server that mounts it does not come back after a reboot ([deploy/README.md](../deploy/README.md)).

The image `latest` exists from the first release on; until then write `ghcr.io/popcan-app/popcan:main`.

On Podman with systemd (Debian, Ubuntu) nothing starts containers with `unless-stopped` at boot: write `restart: always` and run `sudo systemctl enable podman-restart.service`.

## Git access to your skills

You can clone the skills to your computer, edit them in your own editor and push them back. It works over SSH on a port of its own and is off until you turn it on.

1. Publish the port. With the installer: `sudo sh install.sh install --git-port 2222`. It remembers the port for later upgrades; `--git-port off` closes it again. With Docker Compose, add it to the ports: `ports: ["8080:8080", "8081:8081", "20000:20000/udp", "2222:2222"]`. The number is the same on both sides, and the same as in the panel.
2. In the panel, turn on Settings → API and MCP access → Git over SSH, and add the public key of your computer (the line of `~/.ssh/id_ed25519.pub`; `ssh-keygen -t ed25519` makes one).
3. Run the clone command the panel shows. At the first connection, compare the key of the server with the one in the panel.

Only your keys get in, and they can do nothing but clone, fetch and push this one repository. A push passes the same checks and tests as any other change; what asks for new rights waits for you in the panel. `AGENTS.md`, `tsconfig.json` and `.popcan/` in the clone are written by Popcan, so that your editor knows the types; leave them as they are.

Keep the port on your home network or behind a VPN such as WireGuard. Do not forward it on your router: to use it from elsewhere, go through the VPN. If your SSH agent holds many keys, name one for this host with `IdentitiesOnly yes` and `IdentityFile` in `~/.ssh/config`, since the server ends a connection after six wrong keys. If you change the port in the panel, publish the new one too.

## Day to day

- `podman exec popcan popcan doctor` checks the host again. With Docker, write `docker` instead of `podman` in the commands here.
- `podman exec popcan popcan recover-link` prints a one-time link to set a new password.
- `podman logs popcan` shows the server log; it never contains screen content or secrets.
- Backups are made in the panel (Backups) into `backups` in the data directory, always encrypted. Save the backup key from that page outside the server. To move to another server, put a downloaded `popcan-<id>.tar.gz.pcbk` into its `backups` folder as `<id>.tar.gz`, restart Popcan and restore it with the saved key; the phone does not move with it.

## Uninstall

```bash
sudo bash install.sh uninstall           # the server and every container it started; data stays
sudo bash install.sh uninstall --purge   # also the phone's data, external agents with their sign-in, the local speech models, the data directory, the images and the module settings
```

The data directory is the one of the server that is here, or `POPCAN_DATA`. If the server is gone already, set `POPCAN_DATA` when it was not the default.

A tunnel's helper and its key go too, but the tunnel and its DNS records stay in your Cloudflare account. Disconnect the tunnel in the panel first, or delete them at Cloudflare.

The modules stay loaded until the next reboot.
