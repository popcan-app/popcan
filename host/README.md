# host

The machine Popcan runs on: Alpine 3.25 on a server or virtual machine of its own, and nothing else. No other system and no older Alpine is supported here; [deploy/install.sh](../deploy/README.md) still is for those (DECISIONS 292).

| File              | What it is                                                                                                                    |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `setup.sh`        | makes a fresh Alpine 3.25 that machine; run again, it brings the files and packages up to date and keeps `/etc/conf.d/popcan` |
| `packages`        | what it installs                                                                                                              |
| `root/`           | files copied to `/` as they are                                                                                               |
| `popcan.conf`     | becomes `/etc/conf.d/popcan`: address, ports, data directory and image of the server                                          |
| `first.start`     | starts the server after the one restart, and removes itself                                                                   |
| `cloud-init.yaml` | user data for a rented server or a virtual machine; the panel then listens on the machine itself only, reached through SSH    |
| `lima.yaml`       | the same machine on a Mac with Apple silicon                                                                                  |

## What one run does

1. It stops unless the system is Alpine 3.25 without Docker, without data of a Popcan and without another installer's files.
2. It installs the packages, with `linux-lts` instead of `linux-virt`, which has no binder, and copies `root/`.
3. It adds `psi=1` to the kernel's command line, which Android's low-memory killer needs, and sets the boot menu to one second (limine, GRUB or extlinux).
4. A kernel without PSI or binder means one restart, by itself; so does a newer kernel when it is run again. `/etc/local.d/popcan-first.start` then runs `popcan-server` until it works, every 30 seconds, writes its output to the console and to `/var/log/popcan-setup.log`, readable by root only, and is gone afterwards.

The setup link in that output is a secret until the owner exists. `popcan-server` pulls the phone's image in the background.

## The server's container

`popcan-server` reads `/etc/conf.d/popcan`, pulls the image, makes the new container and only then removes the old one, gives files in the data directory to the server's user (uid 65532) and starts the server. Run it after every change of the settings and for every update. When the image cannot be pulled it takes the one that is here; when the container cannot be made, for example because of a setting, the old one goes on running. An image named `localhost/...` is never pulled.

`APP_LINK=off` in `/etc/conf.d/popcan` turns off everything that comes from popcan.app; without it, it is on.

Podman's OpenRC service starts the container at every boot, and the server starts the phone. The container mounts `/run/podman` and not the socket, for the reason in [deploy/README.md](../deploy/README.md#popcan-comes-back-after-a-reboot-on-alpine-with-podman).

`popcan-server` writes the address and port the panel has in the home network to `/etc/conf.d/popcan.address` and shows that file to the container, so that `popcan setup-link` and `popcan recover-link` print a link that opens on another computer. Run it again when the machine gets another address.

The container also sees `/etc/conf.d/popcan`, read-only: by it the doctor knows this machine and names `setup.sh` and not `install.sh`.

## Reaching the panel

`LISTEN=:8080` opens the panel to every network the machine is in. The cloud-init file changes that to `127.0.0.1:8080`, since a rented server is on the internet and the panel speaks plain HTTP. `popcan-server` then prints the command for a tunnel, `ssh -L 8080:127.0.0.1:8080 <user>@<machine>`. Alpine's SSH server forbids tunnels, so `root/etc/ssh/sshd_config.d/popcan.conf` allows those that start at the owner's computer.

## Logs and memory

The caps and jobs are those of [deploy/README.md](../deploy/README.md): `go test ./deploy` runs the jobs of this folder through the same checks and compares the files both have. zram has 150 % of the memory, with swappiness 180; there are no settings for it.

## Tests

`go test ./host` runs the functions of `setup.sh` on files in a temporary directory and `popcan-server` and `popcan-memory` with stubs for the programs they call. `scripts/host-vm.sh` boots Alpine's cloud image in QEMU with `cloud-init.yaml` before a release ([docs/RELEASE.md](../docs/RELEASE.md)).
