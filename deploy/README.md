# deploy

How a host gets ready for Popcan: `install.sh` for a Linux server, `lima.yaml` for a VM on macOS. The steps for owners are in [docs/INSTALL.md](../docs/INSTALL.md); this file says what both leave on the host and what they guarantee.

## Logs: at most about 10 MB, none older than 3 days

Every log Popcan's host writes is capped where it is written, and a daily job (`popcan-clean` in `/etc/periodic/daily` or `/etc/cron.daily`) removes what is left over (DECISIONS 168).

| Log                                        | Cap                                                                                                                                  | Size      |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------ | --------- |
| Popcan's server, the phone and its sidecar | set on each container: `json-file`, `max-size=512k`, `max-file=2` (on Podman one `k8s-file` of 512 KiB)                              | 3 × 1 MiB |
| copy helper, agents, skill runners         | no log (`none`)                                                                                                                      | 0         |
| Podman events (`/run`, in memory)          | `events_logfile_max_size = "1m"`                                                                                                     | 1 MiB     |
| busybox `syslogd` (Alpine)                 | `-s 512 -b 1`: 512 KiB and one older file                                                                                            | 1 MiB     |
| journald (systemd hosts)                   | `/etc/systemd/journald.conf.d/popcan.conf`: `SystemMaxUse=3M`, `RuntimeMaxUse=3M`, files of 1 MiB, `MaxRetentionSec=3day`            | 3 MiB     |
| other files in `/var/log`                  | daily: rotated files (`*.1`, `*.gz`, `*.old`, ...) and files untouched for 3 days go; text logs over 512 KiB keep the newest 256 KiB | ~2 MiB    |

The totals, with the other files counted at four text logs of at most 512 KiB at the daily run:

- Lima VM and Alpine with Podman: 1.5 (containers) + 1 (events) + 1 (syslog) + 2 = 5.5 MiB.
- Alpine with Docker: 3 + 1 + 2 = 6 MiB.
- Debian and Ubuntu with Docker: 3 + 3 (journald) + 2 = 8 MiB; with Podman: 1.5 + 1 + 3 + 2 = 7.5 MiB.

All stay under 10 MB. The container caps are hard; the "other files" line is soft, since a file can grow for a day between two runs of the job.

The engine's defaults cap containers Popcan does not start too: on Podman a drop-in `/etc/containers/containers.conf.d/popcan-logs.conf` (`log_size_max` 1 MiB), on Docker `log-driver` `json-file` with the same `log-opts` merged into `/etc/docker/daemon.json`. The merge keeps every other key, leaves a file alone when it already names a `log-driver` or `log-opts` or is not a JSON object, is checked with `dockerd --validate` where Docker has it (and undone when that fails), and restarts Docker only when no container runs; otherwise the defaults apply at Docker's next restart. Those containers are the owner's and are not counted above. Busybox `syslogd` options that already set a size are kept too. `uninstall --purge` removes the Podman and journald drop-ins; `daemon.json` keeps the merged keys.

The containers of a phone created before these caps keep their old log settings until they are made again (the sidecar on its next image update); running the installer again recreates the server.

## The Lima VM is small

- Alpine's cloud image with `linux-lts` and `linux-firmware-none` (a VM needs no firmware), Podman, `crun`, `netavark`, `nftables` and what `popcan-memory` uses. No containerd, no `git` or `curl`, no documentation: `-doc` packages are removed and `/usr/share/{man,doc,info}` emptied at each boot, with the apk caches.
- It mounts nothing from the Mac (`mounts: []`): Popcan reaches it only through the forwarded Docker socket and the published port. Copy files in with `limactl copy`.
- The daily job also prunes images unused for a day and runs `fstrim /`, so the VM's disk file shrinks on the Mac.
- Binder, PSI, zram, cgroup v2 and `nft_tproxy` stay; the two probes check them at every start.

## Tests

`go test ./deploy` sources `install.sh` with `POPCAN_INSTALL_LIB=1`, which defines its functions and runs nothing, and checks the `daemon.json` merge, the journald and Podman drop-ins, the `syslogd` options and the cleanup job against files in a temporary directory, with stubs for `docker`, `podman`, `journalctl` and `fstrim`. It checks `lima.yaml` too: no mounts, the provision script parses, the caps and the probes are there, and its own cleanup job behaves like the installer's. Booting the VM and running the installer on a host are steps of [docs/RELEASE.md](../docs/RELEASE.md).
