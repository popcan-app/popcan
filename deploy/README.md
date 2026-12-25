# deploy

How a host gets ready for Popcan: `install.sh` for a Linux server, `lima.yaml` for a VM on macOS. The steps for owners are in [docs/INSTALL.md](../docs/INSTALL.md), the machine one phone needs, measured, in [docs/REQUIREMENTS.md](../docs/REQUIREMENTS.md); this file says what both leave on the host and what they guarantee.

## Podman's engine settings are a drop-in

On Podman the installer writes `/etc/containers/containers.conf.d/popcan-engine.conf` (`netavark` with the `nftables` firewall driver, `crun`, or `runc` where AppArmor is on, `k8s-file` logs, `bridge` networking, and `force_port_listen`, without which Podman 6 holds the TCP ports it publishes but does not listen on them, so neither the installer nor Lima sees them) when it sets Podman up, on Alpine on every later run too, on Debian and Ubuntu as well, unless a package that is missing cannot be installed, whether or not the distribution ships its own `containers.conf`; Alpine 3.24's `podman` package does, and without the drop-in netavark falls back to `iptables`, which is not installed (DECISIONS 174). A Podman it did not set up keeps its configuration: there it installs a missing `catatonit` and names `crun` under AppArmor (DECISIONS 242). `uninstall --purge` removes it. `lima.yaml` writes the same two drop-ins, `popcan-engine.conf` and `popcan-logs.conf`, and `go test ./deploy` checks both against the installer's golden files; a VM provisioned before still has the combined `/etc/containers/containers.conf` it wrote then, which the drop-ins override.

## Popcan comes back after a reboot on Alpine with Podman

Alpine's `podman` OpenRC service starts every container with the `always` or `unless-stopped` restart policy in its own `start_post`, before `podman-sock` has fixed the socket's group and recreated the `/var/run/docker.sock` symlink, which lives in `/run` and is gone after a reboot. A server that bind-mounts that symlink cannot start ("cannot stat `/var/run/docker.sock`"), and the failed `start_post` leaves the `podman` service marked stopped. So on a host with `podman-sock` the installer mounts Podman's runtime directory, `/run/podman:/run/podman`, which the `podman` service creates in `start_pre`, and the server dials `/run/podman/podman.sock` when the default `/var/run/docker.sock` does not exist (DECISIONS 193). A directory mount also follows the socket when Podman makes a new one, where a mounted socket file would keep the old one. Podman makes its socket `0600 root:root` every time it starts: at boot, on `rc-service podman restart` and when `supervise-daemon` respawns a crashed `podman system service`, which restarts no dependent service. So `podman-sock` is not a one-shot but a small supervised loop, `/usr/local/sbin/popcan-podman-sock`, that every 2 seconds gives `/run/podman` and the socket to the `docker` group (`2755`, `0660`) and puts the `/var/run/docker.sock` symlink back when it is missing (DECISIONS 194). It runs `after podman` and does not `need` it, so a container that fails in `podman`'s `start_post` and leaves `podman` marked failed does not keep the socket closed to the server and to the host's `docker` wrapper. For up to 2 seconds after Podman makes a new socket the server cannot open it; its next call works. Every run of the installer writes both files anew and restarts `podman-sock`, also on a host set up before, and `lima.yaml` writes the same two; `go test ./deploy` checks them against `testdata/podman-sock` and `testdata/popcan-podman-sock`, runs the loop against a socket that is replaced, and checks the server's mounts per engine. Docker hosts and Podman without OpenRC keep the `/var/run/docker.sock` mount. Starting the server yourself on Alpine with Podman, with Docker Compose or in the Lima VM, mount `/run/podman:/run/podman` instead of the symlink too ([docs/INSTALL.md](../docs/INSTALL.md)). `popcan doctor` opens the socket it finds instead of only looking for it, so a socket the server may not open fails the check.

## Popcan comes back after a reboot on Podman with systemd

Docker starts its `unless-stopped` containers itself. Podman has no daemon, and `podman-restart.service` does not help: on Debian 13 it is off, and in Podman 4.9 and 5.4 it starts only containers with the policy `always`. So on Podman with systemd the installer adds `popcan-server.service`, which starts the container `popcan`, and nothing else, after the network, Podman's socket and `popcan-binder`, and tries again every 10 seconds when that fails. The server then starts the phone. Stopping the unit stops the server. A server the owner stopped by hand comes back at the next boot, as on Alpine; `systemctl disable popcan-server` prevents that. Without a container `popcan` the unit does nothing, but an error of Podman counts as a failed start and is tried again; `uninstall` and a later run on Docker remove it (DECISIONS 250).

## Port for calls

The sound of calls uses one UDP port, 20000, which the installer publishes on every address of the host, also when the panel listens on one address only: a browser sends the sound straight to the host. Popcan listens on it only once a call or a check needs it, and answers nobody it has no call with. `--call-port 21000` publishes another, which must then be set in the panel too (Numbers → Lines → Call connection), and `--call-port off` none; later runs keep either. When something else on the host has the port, the installer says so and goes on without it. A firewall in front of a rented server is the owner's to open: UDP 20000. The panel has a check (Numbers → Lines → Call connection) that sends sound both ways. Popcan does not listen for SIP phones, so no port for SIP itself is needed (DECISIONS 276).

## Port for published pages

Port 8081 of the container is published beside the panel, on the same address of the host. It serves published pages only and never accepts a session (DECISIONS 273). `--pages-port 9001` publishes it as another port and `--pages-port off` closes it; the label `app.popcan.pages-port` remembers that. When the port is in use on the host, the installer says so and leaves it out.

## What a later run keeps

The installer reads from the server that is here, before it replaces it: the panel's address, the data directory, the image, port 443, the port for git, the port for call sound and the port for pages. A variable or option wins, and what was kept is said. It stops, before it changes anything, when the panel is published on no address of the host or on several, or when the data is not in a directory of the host: guessing could open the panel to every network or start on an empty folder. `uninstall --purge` and `modules` take the data directory the same way. Podman reports an address that was not named as `0.0.0.0`, so from the second run on the panel is published on that.

The old container is the only record of all this, so the installer renames it to `popcan-before` and stops it, and removes it only once the new one has started. When anything between fails, or the terminal goes away, the old server gets its name back and runs again; when the installer itself was killed there, its next run, `modules` or `uninstall` does that first. A new server that did not start also leaves the full command to repeat (DECISIONS 251).

Without `POPCAN_IMAGE` a new install pulls `latest`. Only when the registry says that there is no such tag does it take `main`; a failed download stops it.

## Binder without binderfs (Debian)

`binder_driver` reads the same two files as the server (`internal/binder`): a `binder` major in `/proc/devices` means binderfs, `binder`, `hwbinder` and `vndbinder` in `/proc/misc` a driver without it. For the second kind the installer adds `/usr/local/sbin/popcan-binder` and `popcan-binder.service`, which runs before Docker, Podman and `podman-restart` at every boot and makes the three nodes with the minors of this boot in `/dev/popcan-binder`. Android needs them at 0666, but such a binder is one for the whole host and tells the phone the caller's uid as it is: with `/dev/binder` at 0666 the host's user 1000 would be Android's `system`. So the folder is for root only, `/dev/binder` stays at the kernel's 0600, and the engine, which is root, passes the nodes to the phone's container (DECISIONS 235). This keeps other users of the host out, but not one with uid and gid 1000: Android's own daemons run as those without a user namespace, on every kernel, and the host's user reaches the phone's `/dev` through `/proc/<pid>/root` of one of them (DECISIONS 239).

The unit names no socket in `Before=`: sockets start before `basic.target` and services after it, so systemd would drop `podman.socket` to break the cycle. After the nodes the script writes the boot id and the minors to `binder-nodes` in the data directory, which the doctor reads. `install.sh modules` does only this part and the module settings, for a server started another way.

Only Ubuntu and its derivatives have `linux-modules-extra-<kernel>`; the installer asks for it there alone and shows apt's error. On Debian's cloud kernel it stops and names the packages.

## Memory

`popcan-memory` gives zram 150 % of the RAM (`POPCAN_ZRAM_PERCENT`, zstd first), sets `vm.swappiness` to 180 while zram is the only swap and 100 with a disk swapfile beside it, and `vm.page-cluster` to 0; all of it stays configurable in `/etc/popcan-memory.conf` (DECISIONS 175). With half the RAM as zram, a phone's swap on 2 GiB hosts peaked at 270-380 MiB (44-190 MiB at the lowest), compressed into 45-103 MiB; from 4 GiB almost nothing. With 150 % it peaked at 399-452 MiB in 57-80 MiB of RAM, and Android closed at most one background app when a page opened, against 3-16 before. A disk swapfile (`POPCAN_SWAPFILE`) is skipped on a disk that reports itself rotational unless `POPCAN_SWAPFILE_FORCE=1`, and the virtual disks measured all did. `popcan doctor` fails a host whose RAM plus swap is under 1792 MiB, where Android cannot reserve the 1.5 GiB it asks for at boot (DECISIONS 174, [docs/REQUIREMENTS.md](../docs/REQUIREMENTS.md)).

## Logs: at most about 8 MiB, emptied after 3 quiet days

Every log Popcan's host writes is capped where it is written, and an hourly job (`popcan-logs`: a systemd timer on systemd hosts, else `/etc/periodic/hourly` or `/etc/cron.hourly`) holds the rest of `/var/log` to a budget (DECISIONS 168, 170, 245). A daily job (`popcan-clean`) prunes old images without a name and temporary files.

Images pulled by digest have no tag, so on Docker `image prune` takes them as soon as no container runs them. The server and the installer therefore tag what Popcan pins as `localhost/popcan/pinned:<first 16 characters of the digest>`; the server removes such tags when it no longer pins them, with their images unless the owner gave those a tag of his own ([internal/devices/docker](../internal/devices/docker/README.md)). The installer itself prunes nothing: it removes the image of the server it replaced, unless that has a tag or a container.

| Log                                        | Cap                                                                                                                                      | Size      |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------- | --------- |
| Popcan's server, the phone and its sidecar | set on each container: `json-file`, `max-size=512k`, `max-file=2` (on Podman one `k8s-file` of 512 KiB)                                  | 3 × 1 MiB |
| copy helper, agents, skill runners         | no log (`none`)                                                                                                                          | 0         |
| Podman events (`/run`, in memory)          | `events_logfile_max_size = "1m"`                                                                                                         | 1 MiB     |
| journald (systemd hosts)                   | `/etc/systemd/journald.conf.d/popcan.conf`: `SystemMaxUse=3M`, `RuntimeMaxUse=3M`, files of 1 MiB, `MaxRetentionSec=3day`                | 3 MiB     |
| everything else in `/var/log`              | `popcan-logs`, hourly: a budget of 2 MiB for all files together, `syslog`, `kern.log`, `auth.log`, `wtmp`, `btmp` and `popcan/` included | 2 MiB     |

`popcan-logs` deletes rotated files (`*.1`, `*.gz`, `*.old`, ...), empties in place every file untouched for 3 days, and then, largest first, cuts text logs to their newest 64 KiB and empties other files until the whole of `/var/log` outside the journal fits 2 MiB; if cutting is not enough, it empties text logs too. Files are emptied or cut in place, never deleted, so a daemon that holds one open keeps writing to it and its space comes back. `lastlog` and `faillog` (indexed by user, a few KiB) and the journal (capped by journald) are left alone. Busybox `syslogd` on Alpine rotates at 200 KiB with one older file (`-s 200 -b 1`, busybox's default size), inside the same budget.

The totals at the end of each hourly run:

- Lima VM and Alpine with Podman: 1.5 (containers) + 1 (events) + 2 (`/var/log`) = 4.5 MiB.
- Alpine with Docker: 3 + 2 = 5 MiB.
- Debian and Ubuntu with Docker: 3 + 3 (journald) + 2 = 8 MiB; with Podman: 1.5 + 1 + 3 + 2 = 7.5 MiB.

10 MB is 9.54 MiB, so the largest leaves 1.5 MiB for what `/var/log` gains within one hour; the container, events and journald caps are hard. Without systemd or cron (a bare container host) no job runs and only the hard caps hold; the installer says so.

The engine's defaults cap containers Popcan does not start too, without taking a setting from the owner. On Podman a drop-in `/etc/containers/containers.conf.d/popcan-logs.conf` (`log_size_max` 1 MiB). On Docker `log-driver` `json-file` with the same `log-opts` is merged into `/etc/docker/daemon.json`, keeping every other key, and only when:

- a local `dockerd` runs, not from snap, and its own flags name no `--log-driver`, `--log-opt` or `--config-file` (`dockerd` refuses to start when a flag and the file both set one);
- the file is a JSON object without `log-driver` or `log-opts`, and `dockerd --validate` accepts it where Docker has that flag.

Docker is restarted only when no container runs. When it does not come back, the file is put back as it was and Docker restarted again; only if that fails too does the installer stop. A host without systemd or OpenRC gets the file and the caps apply at Docker's next start. Containers Popcan does not start are the owner's and are not counted above.

`uninstall --purge` removes the drop-ins, the jobs and their timers. The keys merged into `daemon.json` and the `-s 200 -b 1` added to `SYSLOGD_OPTS` in `/etc/conf.d/syslog` stay, since the owner may have come to rely on them.

The containers of a phone created before these caps keep their old log settings until they are made again (the sidecar on its next image update); running the installer again recreates the server.

## The server's container is locked down

`install.sh` starts the server with no capability (`--cap-drop ALL`), `no-new-privileges` and a read-only root. It can write to two places:

- `/data`, the data directory. SQLite sorts and vacuums there too (`SQLITE_TMPDIR` in the image), since a large database does not fit in memory.
- `/tmp`, a tmpfs of 64 MiB without `exec`: what a type check or an OpenVPN tunnel needs for a moment. Databases and files of skills' tests, up to 80 MiB for one, go to `/data/tmp`.

The engine's socket stays the one powerful thing it holds: whoever controls it controls the host. No option here changes that; it is what starting a phone needs.

With `POPCAN_TLS=1` on Podman the container also gets `net.ipv4.ip_unprivileged_port_start=443`, because the server is no root and Podman, unlike Docker, does not let it listen on 443 otherwise. Running the installer again gives an existing server all of this and keeps port 443 when the old container publishes it and `POPCAN_TLS` is not set; `POPCAN_TLS=0` closes it.

One host goes without `no-new-privileges`: a Podman the installer did not set up that runs `crun` while AppArmor is on. There that option keeps the server from ending its own children, such as OpenVPN of a removed exit or a type check that takes too long (DECISIONS 248). The installer says so; with `runc` the next run adds it.

`scripts/image-smoke.sh` starts every built image the same way.

## The data directory belongs to the server's user

Before it changes anything, the installer looks for files in the data directory that the server's user (uid 65532) does not own, for example after a copy made as root. In a folder with a `popcan.db` it gives them to that user, after the old server is gone and before the new one starts, without following links. It stops, with the name of a file, when the folder has no `popcan.db`, which may mean a wrong `POPCAN_DATA`, or when such a file has a second name outside the folder. `install.sh modules` mends the files too, unless a running container has the folder mounted or the engine does not answer: then it asks for the server to be stopped first. `binder-nodes` stays root's.

## The kernel's log outlives the journal's cap

3 MiB of journal can be gone within hours, with it the reason of a crash. On hosts with systemd `popcan-kernel-log` copies what the kernel said to `/var/log/popcan/kernel.log`, at boot and every hour before the journal is cut, and at the next boot finishes that file from the journal and keeps it as `kernel.previous.log`. Each holds up to 256 KiB, the first 64 KiB of the boot and the newest rest. They count in the 2 MiB of `/var/log`, but `popcan-logs` never cuts them, so the arithmetic above does not change. Only one copy of the script works at a time (`flock`). After a sudden power cut the file ends with the last line the journal had written to the disk. Alpine has no journal; there the kernel writes to `/var/log/messages`.

## The Lima VM is small

- Alpine's cloud image with `linux-lts` and `linux-firmware-none` (a VM needs no firmware), Podman, `crun`, `netavark`, `nftables` and what `popcan-memory` uses. No containerd, no `git` or `curl`, no documentation: `-doc` packages are removed and `/usr/share/{man,doc,info}` emptied at each boot, with the apk caches. A VM provisioned before this swaps its firmware for `linux-firmware-none` and drops the `git` and `curl` Popcan used to install, once (`/etc/popcan-slim` marks it done).
- It mounts nothing from the Mac (`mounts: []`): Popcan reaches it only through the forwarded Docker socket and the published port. Copy files in with `limactl copy`. A VM for device's `make it`, which runs the checkout from the Mac's path inside the VM, is started with the home directory mounted read-only, as Lima does by default: `limactl start --set '.mounts=[{"location":"~"}]' deploy/lima.yaml`; device's `make network` also needs `limactl shell <vm> sudo apk add curl`.
- The daily job also prunes images unused for a day and runs `fstrim /`, so the VM's disk file shrinks on the Mac.
- Binder, PSI, zram, cgroup v2 and `nft_tproxy` stay; the two probes check them at every start.

## Tests

`go test ./deploy` sources a copy of `install.sh` without its last line (`main "$@"`), so it defines the functions and runs nothing, and checks them against files in a temporary directory with stubs for `docker`, `dockerd`, `podman`, `journalctl` and `fstrim`: what a later run keeps of the server that is here and when it stops, which image it takes for the answers of Docker and Podman, the unit that starts the server on Podman, which binder it finds in saved `/proc` files, always the same as the server, what it does without one and the nodes it makes, the `daemon.json` merge (cases, golden files and a property test over generated objects), when `cap_docker_logs` merges, validates, restarts, puts the file back or stops, which caps `cap_logs` picks per engine and init system, the log options, the lockdown and the engine mounts of the server's `docker run`, whose files `prepare_data` and `repair_data` accept, repair or refuse, what `popcan-kernel-log` keeps over boots with a stubbed journal, what `uninstall --purge` removes and that it stops every unit on a host that lacks one of them, that `systemd-analyze` (where there is one) finds no ordering cycle with `popcan-binder.service`, the journald and Podman drop-ins, `podman-sock` with its loop, which it also runs against a socket that Podman replaces, and the systemd units (golden files in `testdata/`, rewritten with `-update`), the `syslogd` options, and the log budget and cleanup jobs. It checks `lima.yaml` too: no mounts, the provision script parses, the caps, the one-time slimming and the probes are there, and its own jobs behave like the installer's. Booting the VM and running the installer on a host are steps of [docs/RELEASE.md](../docs/RELEASE.md).
