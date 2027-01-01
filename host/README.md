# host

The machine Popcan runs on: Alpine 3.25 on a server or virtual machine of its own, and nothing else. No other system and no older Alpine is supported (DECISIONS 292, 349). The steps for owners are in [docs/INSTALL.md](../docs/INSTALL.md); this file says what is on the machine and why.

| File              | What it is                                                                                                                          |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `setup.sh`        | makes a fresh Alpine 3.25 that machine; run again, it brings packages, files and settings up to date and keeps `/etc/conf.d/popcan` |
| `helper.conf`     | becomes `/etc/conf.d/popcan` with `setup.sh --helper`: a machine that works for a Popcan elsewhere                                  |
| `packages`        | what it installs                                                                                                                    |
| `root/`           | files copied to `/` as they are                                                                                                     |
| `popcan.conf`     | becomes `/etc/conf.d/popcan`: address, ports, data directory and image of the server                                                |
| `first.start`     | starts the server after the one restart, and removes itself                                                                         |
| `cloud-init.yaml` | user data for a rented server or a virtual machine; the panel then listens on the machine itself only, reached through SSH          |
| `lima.yaml`       | the same machine on a Mac with Apple silicon                                                                                        |

## What one run does

1. It stops unless the system is Alpine 3.25 without Docker, and without data or files of a Popcan that this folder did not set up.
2. It installs the packages, with `linux-lts` instead of `linux-virt`, which has no binder, and copies `root/`. A machine that came with `linux-virt` is a virtual one, so it gets `linux-firmware-none` and none of the firmware for real hardware. Its device trees go too: they take 83 MB of a `/boot` of 212 MB on arm64, and the next kernel would find no room.
3. It adds `psi=1` to the kernel's command line, which Android's low-memory killer needs, and sets the boot menu to one second (limine, GRUB or extlinux).
4. A kernel without PSI or binder means one restart, by itself; so does a newer kernel when it is run again. `/etc/local.d/popcan-first.start` then runs `popcan-server` until it works, every 30 seconds, writes its output to the console and to `/var/log/popcan-setup.log`, readable by root only, and is gone afterwards. The setup names its three steps, and during the downloads `popcan-still` says every minute that the work goes on, for how long, and whether the disk is what makes it slow.
5. When it is run again it restarts Podman only if the packages or settings of the engine changed since Podman was started, because the phone's API is away for some seconds then. The apps on the server go on for the same reason: their engine restarts only with another Podman or another `apps.conf`.

The setup link in that output is a secret until the owner exists. The server downloads the phone's image itself as soon as it runs, and the panel shows how far that is.

## The server's container

`popcan-server` reads `/etc/conf.d/popcan`, pulls the image, makes the new container and only then stops the old one, gives files in the data directory to the server's user (uid 65532) and starts the new server. When that does not start, the old one gets its name back and runs again; when `popcan-server` itself was cut off there, its next run does that first. Run it after every change of the settings and for every update. When the image cannot be pulled, or its signature does not fit, it says so and takes the one that is here; when the container cannot be made, for example because of a setting, the old one goes on running. An image named `localhost/...` is never pulled or checked. It stops before it changes anything when `DATA` is a folder with files of others and no `popcan.db`, since that is probably the wrong folder.

**Popcan's own files come out of the same image** (DECISIONS 566). The image has `root/` and `packages` in `/usr/local/share/popcan/host`. Once the image is checked, `popcan-files take` mounts it read-only by its ID, compares, writes every file that differs beside its place and then renames them all. An image that has anything but folders and plain files there, a link for example, is refused, and of the modes only whether a file can be run comes along. The files of before wait in `/var/lib/popcan-files/before` until the new server has shown that it works. Then the new `popcan-server` goes on, with the ID as its fourth word, and makes the folders of `popcan-apps ground`. When the server does not start, or the run ends early for any reason, the files go back once the old server runs again. One `popcan-server` works at a time and another waits for it: the outer process holds `/run/popcan-server.lock`, starts itself again for the work and puts the files back when that fails, with the `popcan-files` of before. So new scripts that do not even start are taken back too. A run that was cut off is ended by the next one, which `popcan-wishes` begins at the start of the machine; so does one that was cut off between the two containers, unless `popcan-off` was used. Helpers and servers that follow another one take the same way, and so does an image of the owner. An image without that folder leaves the files as they are. So does a run with another file of settings than the one beside these scripts.

- `popcan-wishes` is not restarted, which would cut off a wish. It looks after each round whether its file is another one and goes on as that.
- `podman-sock` restarts and `sshd` reads its settings again when their files changed. Podman, the engine for server apps, the phone and the apps go on.
- `/etc/conf.d/popcan` and what begins with that name are never taken from the image.

**What stays with `setup.sh`:** the packages in `packages`, the services in `root/usr/local/lib/popcan/services` (add a new one there, or nobody hears that it is missing), the kernel and its command line, and everything Alpine reads only at a start: `modules-load.d`, `sysctl.d`, `/etc/conf.d`, `/etc/containers`, `/etc/popcan/apps.conf` and the service file of `popcan-wishes`. Files of the last kind come with an update and count after `setup.sh` or a restart of the machine; `/run/popcan-setup` names them until then. `popcan-system` writes `setup none`, `parts` or `settings` into its report, and the panel shows the command (DECISIONS 567). A report without that line is from a machine whose scripts do not know `popcan-files` yet. It needs `setup.sh` once. A file that a new version no longer has stays where it is.

`popcan-image` brings the image here for it, for `popcan-join` and for `popcan-wishes`. The Popcan that is on the machine names the new image by its digest after it checked who built it (`popcan release find`, in a container without rights or data), and only that digest is pulled; then it gets the name in the settings. So the name of an image here always means one that was checked. Exit code 3 is a signature that does not fit: nothing changed. For the first image, and for a version from before this check, there is nobody on the machine to ask. Then the image is pulled, and GitHub is asked over HTTPS whether the workflow of Popcan built it, before it runs. When GitHub knows of no such build the image is removed again. When GitHub does not answer, for example because too many asked from this address, the script says so and goes on. An image that is not below `ghcr.io/popcan-app/` is the owner's own and is not checked.

`IMAGE=ghcr.io/popcan-app/popcan:latest` means the newest release, never an older one than the one that runs. A version such as `:0.2.0` stays at that one, and `:main` follows every push, for tests.

The container has no capability, `no-new-privileges` and a read-only root. It can write to `/data`, where SQLite also sorts and vacuums, and to `/tmp`, 64 MiB in memory without `exec`. Podman's socket stays the one powerful thing it holds: whoever controls it controls the machine, and starting a phone needs it.

`APP_LINK=off` in `/etc/conf.d/popcan` turns off everything that comes from popcan.app; without it, it is on. `APP_LINK=no-statistics` leaves news and support on and sends no numbers about use. `setup.sh` and `popcan-server` never change that file, so the choice stays across updates.

`MACHINE` in the same file is the kind of machine the statistics name: `mac` from `lima.yaml`, `server` from `cloud-init.yaml`, and otherwise what `setup.sh` reads from the machine when it makes the file: `pc` for a computer or notebook, `server` for a rack or a virtual machine. An installer that runs Popcan inside of another system writes it. The server reads it there and says `unknown` for an empty or another word.

Podman's OpenRC service starts the container at every boot, and the server starts the phone. The container mounts `/run/podman` and not the socket, for the reason below.

`popcan-server` writes the address and port the panel has in the home network to `/etc/conf.d/popcan.address` and shows that file to the container, also to that of a helper, which tells the main server its port from it, so that `popcan setup-link` and `popcan recover-link` print a link that opens on another computer. When the router gives the machine another one, `popcan-addresses` writes that into the same file. `ADDRESS` in the settings replaces that address: `lima.yaml` sets it to `localhost`, since the virtual machine's own address opens nowhere else. It also sets `APPS_PORT` to 8082, which it forwards to the Mac.

`APP_PORTS=8100-8163` publishes a port for each server app on the address of the panel, and an empty value closes them. `popcan-server` tells the server in `/etc/conf.d/popcan.app-ports`: `open`, `closed`, or `taken 8101` when something else on the machine uses a port of that range. Then the server starts without any of them, since a taken port would keep it off; make the port free and run `popcan-server` again. A port of Popcan itself in that range, such as `LISTEN=:8110`, closes them too. The same happens at boot when the other program was first: Podman does not start the server then, and `/etc/local.d/popcan-ports.start` runs `popcan-server`, which also downloads the newest image.

The server's user reads these files, so these scripts set their modes themselves: at the first start they run with `umask 077`, which keeps the log with the setup link to root.

`popcan-addresses` writes the machine's own addresses to `/etc/conf.d/popcan.addresses`, for a server and for a helper: with every run of `popcan-server`, at boot, every hour and, from `popcan-wishes`, twice a minute. The file is written in place with one write, blanks at its end when the list got shorter, because the container has this very file. The container sees none of them otherwise, and the server keeps the phone's apps from the public ones (DECISIONS 391).

It also mends `popcan.address`, in the same way, when the machine no longer has the address in it. An address that is still there stays, also when another network card is the way out now. The address of a VPN, of a tunnel or of a network of the engine is never taken: their cards are known by their kind (`ip -d link`) and by the usual names. The card the panel is known by is kept in `/etc/conf.d/popcan.card`. While it has no address, only that of another card with a router behind it is taken, or else the old one stays, and when it has one again that counts again. `popcan-server` asks `popcan-addresses` for the address too. Neither `ADDRESS` nor one that `LISTEN` names is ever changed. Apps that hold their own address are made again for a new one, so after a change `popcan-wishes` leaves the file alone for ten minutes: a router that gives two addresses in turn costs a restart then and not one after another.

## A machine that helps another one

`setup.sh --helper` makes the same machine with `ROLE=helper` in `/etc/conf.d/popcan`, and the role stays: neither kind is set up again as the other. `popcan-server` then starts `popcan helper` in the same container, with the same limits and the same socket of Podman, but without a published port, an address or a setup link. Until it joins, the container waits.

`popcan-join <address of the panel> <code>` runs `popcan helper join` once and then `popcan-server`. A helper that already runs here stops first and comes back when the join fails. The new one begins with the image of the settings, whatever a Popcan before had chosen. When a phone of a Popcan before is still there, it says so and does nothing; `--delete-phone` at the end deletes that phone with its data. A server that was replaced and that the new Popcan knows as one of its servers comes back as that one: it keeps its phone and its apps, and is asked for `--delete-phone` only when that Popcan has its phone on another server.

A server that another one took over from (`replaced` in `machine/role.json`) can join that one as well. The command says what becomes of the server and waits for `yes`; without a terminal it needs `--replaced`. The data of the old Popcan moves to `replaced/<time>` in the data directory, where nobody deletes it, and `popcan take-back` ends. Then `/etc/conf.d/popcan.role` says `helper`. When the join fails, nothing changed. Any other server is refused.

`popcan-address <address of the panel>` is for a helper whose Popcan has another address, after a restore on a new server. It stops the helper's container, writes the address into the bond with `popcan helper address`, without a network, and starts the container again. The phone and the apps go on. Whoever answers at the address still has to prove the main key.

**Wishes.** The helper, and the server too, cannot act as root on the machine. It writes files into `host/` of the data directory, and `popcan-wishes`, a supervised loop of root, looks at them every 2 seconds. It opens only regular files, no links, takes at most 4 KiB, and carries out only what has exactly the known form:

| File        | What it may say                               | What root does                              |
| ----------- | --------------------------------------------- | ------------------------------------------- |
| `image`     | a digest, `sha256:` and 64 characters         | `popcan-server` with that image of Popcan   |
| `role`      | `server` or `helper`                          | `popcan-server` with the other container    |
| `apps`      | `on` or `off`                                 | starts or stops the engine for server apps  |
| `addresses` | public addresses of the machine, one per line | puts them into the fence around server apps |
| `system`    | `look`, `update` or `restart`, and a number   | `popcan-system` with that word, once        |
| `disks`     | one order of the table below                  | `popcan-disks`, once ([Disks](#disks))      |

`role` comes with a move of the main server (DECISIONS 424, 425). The other container gets the very image that runs, and nothing is downloaded. It has 60 seconds to say that it works, or the one before comes back; a wish that failed is tried again once in a minute. What worked is in `/etc/conf.d/popcan.role` and beats `ROLE` in the settings. A helper that becomes a server has the ports of `popcan.conf` and 20001/udp, unless its settings name others.

`image` counts on a helper only, and on a server that stands aside, which has `machine/role.json` in its data. The image always comes from `ghcr.io/popcan-app/popcan`; the wish names no other place. What cannot be downloaded is tried again every minute, and the helper runs on meanwhile. An image whose signature does not fit is not tried again until another wish or a start of the loop. A new helper has 60 seconds to say that it works. Otherwise the one before it comes back, since nobody may be near the machine to mend it, and the same digest is not tried again until the loop starts anew. The digest that worked is in `/etc/conf.d/popcan.image` and stays for later runs of `popcan-server`.

`popcan-uninstall` works as on a server. It cannot tell the main machine, so the owner removes the helper in the panel too.

## Updates of Alpine

`popcan-system` keeps Alpine's packages and the kernel up to date (DECISIONS 493). Alpine is asked once a day, by `/etc/periodic/hourly/popcan-system`; nothing is installed by itself. What waits, what goes on and how the last wish ended stands in `/run/popcan-host/system`, which the server reads. The log is `/var/log/popcan-system.log`. As root, `popcan-system look`, `update` and `restart` do the same by hand.

- `update` installs everything but `linux-lts`. The kernel that runs could load no module any more once its files are replaced. Podman and sshd are restarted when their files changed; the phone goes on. When other programs of the machine still run with replaced files, the report says that a restart is due.
- `restart` installs a new kernel when one waits, looks whether it has binder, whether its start file belongs to it and whether `/boot` had the room, stops the server and the phone in order, and restarts the machine.
- `settle` runs at every start (`/etc/local.d/popcan-system.start`). After a new kernel it waits up to ten minutes for binder, memory pressure, Podman and the server.

**The way back.** Before anything changes, the files of the packages in question, Alpine's list of what is installed and the kernel's start file are kept in `/var/lib/popcan-system/before`. When the machine does not work afterwards, they are put back: after `update` at once, after a new kernel with one more restart. Alpine keeps one kernel only, and its mirrors only the newest version of a package, so `apk` alone has no way back.

When they cannot be put back, for example because the disk is full, they stay there, the report says `no-way-back`, and the next start or the next wish tries that again before anything else. Make room and do not restart the machine by hand before that.

What this does not cover:

- A kernel that does not come as far as the start scripts. Nothing on the machine runs then, and it needs the console of the provider or a rescue system: unpack `/var/lib/popcan-system/before/files.tar` over the disk.
- Files of settings: `apk` puts a new version of one that was changed beside it as `.apk-new`.
- A new release of Alpine, which comes with `setup.sh`.

## Disks

`popcan-disks` is the part of root that looks at disks and changes them (DECISIONS 570, 571). It and the server talk through two files. Examples of both are in `testdata/disks`; the tests of `host` and of `internal/disks` read the same ones.

**This guards against mistakes, not against somebody who took over the server:** the server holds the socket of root's engine and could do anything here. Root's checks are there for a page that is old, a disk that was exchanged and our own faults.

### The wish

`$DATA/host/disks`, written by the server beside and renamed: one line, one blank between two words, 4 KiB at most, no link. A number is up to 16 digits and is done once. Root passes over everything in another form.

| Line                                      | What root does                                                                                                    |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `look <number>`                           | lists all disks anew and asks them for their health                                                               |
| `use <number> <id> [older]`               | puts a disk of a Popcan on its list and opens it; `older` takes one with older files than it had last time        |
| `guest <number> [<print>]`                | opens a drive to look at, without changing it; without a print it closes it                                       |
| `close <number> <id>`                     | closes a disk, so that it can be unplugged                                                                        |
| `forget <number> <id>`                    | takes a closed or missing disk off the list                                                                       |
| `check <number> <id>`                     | starts to read all of a disk                                                                                      |
| `erase <number> <print> empty` or `files` | erases one drive, makes a disk of it, puts it on the list and opens it; the last word is what the owner saw there |

`<id>` is the id of a file system in lower case, `<print>` 64 hex digits that name a drive as it is now. There is no name of a device, path, option or size in a wish. The server writes the next one once the report has the number of the last with its end, or after two minutes.

### The report

`/run/popcan-host/disks`, written beside and renamed, 256 KiB at most: lines of words with exactly one blank between two. `-` is a word that is not known or empty. Times are Unix seconds, sizes bytes, both whole numbers. The first line is `format 1`, and `boot` and `at` are always there. The server passes over a line with another number of words.

| Line                                                                           |                                                                                                                                                                                                                                                      |
| ------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `format 1`                                                                     |                                                                                                                                                                                                                                                      |
| `boot <word>`                                                                  | another one after each start of the machine, up to 64 characters                                                                                                                                                                                     |
| `at <time>`                                                                    | when this was written                                                                                                                                                                                                                                |
| `machine <pc, server or mac>`                                                  | `MACHINE` of `popcan.conf`                                                                                                                                                                                                                           |
| `wish <order> <number>`                                                        | the last wish root took up                                                                                                                                                                                                                           |
| `ended <code> <time> <id>`                                                     | how it ended; missing while it goes on. `<id>` is the disk an erase made, else `-`                                                                                                                                                                   |
| `drive <n> <print> <size> <bus> <turning> <contents> <maker> <model> <serial>` | `<n>` counts from 1 and joins it with its parts; bus `sata nvme usb virtio other`; turning `1` or `0`; 32 drives                                                                                                                                     |
| `part <n> <k> <size> <type> <label> <id>`                                      | after its drive; `<k>` is the number of the part, 0 for a drive that is not divided; type and id as `blkid` says; 8 for each drive                                                                                                                   |
| `disk <id> <state> <size> <free> <errors> <damage> <checked> <changed>`        | each one on the list, 32; `<free>` is `-` while it is not open; `<errors>` failed reads and writes and `<damage>` wrong blocks since it is on the list, `<checked>` when it was read through to the end, `<changed>` when something was written last |
| `work <id> check <percent> <since>`                                            | goes on beside the orders                                                                                                                                                                                                                            |
| `damaged <id> <path>`                                                          | a file below `apps` or `backups` with wrong contents, each once; 20 in all, paths up to 512 bytes                                                                                                                                                    |
| `guest <print> <type> <size> <used> <count>`                                   | the drive that is open to look at; `<count>` is how many names lie at its top                                                                                                                                                                        |
| `folder <name>`                                                                | after `guest`: the names at its top, folders first; 50                                                                                                                                                                                               |

- Contents: `system` the machine needs it, `other` something else uses it, `empty`, `files`, `unknown` nothing readable, `locked` encrypted, `member` part of a group of another system, `popcan` a disk of a Popcan, `unfinished` an erase was cut off.
- States: `here`, `read-only`, `away`, `broken`, `older`, `double`, `closed`, `held`.
- Codes: `ok changed used double busy working away broken older foreign unreadable old cut-off failed`.
- Maker, model, serial number, type, label, the id of a part, paths and names are words of strangers: blanks at the ends are cut, then at most 64 bytes (a path 512), then every byte but `A-Z a-z 0-9 . _ ~ -` as `%` and two capital hex digits. A word that is `-` itself is `%2D`.

What a drive said of its health stands in `/run/popcan-host/disk-health/<print>.json`, as `smartctl` wrote it. Root does not read it. When the drive answered is in the file itself, as `local_time`. A drive that sleeps is not woken for it, and the file of before stays.

A drive that did not answer is asked again after an hour, the others once a day.

### How disks are opened

`popcan-disks ground` makes `/var/lib/popcan-disks` before Podman starts: a small read-only file system in memory. The folder of a disk, named by its id, is there only while the disk is open, so nothing can be written to the main disk in its place, not even by an engine that makes missing folders. It is mounted once in each start of the machine, because an engine does not see what is mounted over the folder later; `setup.sh` restarts the engine for server apps when it runs from before. The server and the helper see it at the same path, and disks that come later too.

`popcan-wishes` starts `popcan-disks see` when a drive or a mount came or went, and every 5 minutes: every 10 seconds while an app still holds a disk that is gone, and every minute during a check. All orders take one lock and hold it for seconds; a check goes on beside them.

- **Only disks on root's list, `/var/lib/popcan-disk-list`, are opened by themselves.** The list keeps the count of changes of each disk. One that comes back with a lower count is an old copy, stays closed and is reported as `older`.
- **Disks are btrfs, opened with `nosuid,nodev,noatime`.** At its top a disk has `cards` and `backups` of the server, `apps` of the apps' user with `data` and `shared`, and `.popcan-disk` with its id. When one of them is a link, or a file in place of a folder, the disk is not taken.
- **A disk is `closed` only when the kernel has let go of it.** An unmount alone proves nothing, since an app in its own view of the mounts can hold it. When something still does, the disk is opened again and the answer is `busy`.
- **A drive to look at** is made read-only first, and its largest part that can be read is opened at `guest/drive`, in a folder of root alone, without its journal. It is closed by the next start of the machine.
- **A check** reads 100 MB a second at most and goes on after a restart. Nothing is ever repaired by force.

### Before a drive is erased

Root looks again, right before the first write. Any of these ends the order, and nothing changed:

| It is refused when                                                                                                                                                           | Answer    |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------- |
| the wish is older than 2 minutes, or from the future                                                                                                                         | `old`     |
| no drive has this print any more, or the owner saw it empty and it is not                                                                                                    | `changed` |
| it is not empty and looks like another drive: the same serial number, or none and the same maker, model and size                                                             | `double`  |
| the machine needs it, or root does not find the drive of the system                                                                                                          | `used`    |
| it is mounted, swap, a part of something else or named in `/etc/fstab`; a program has it open; the kernel refuses to read its table anew, as it does for a mount nobody sees | `used`    |
| its disk is on the list, open or not: first it is closed and forgotten                                                                                                       | `used`    |
| it has less than 1 GiB                                                                                                                                                       | `failed`  |

A line of `/etc/fstab` for `/dev/usbdisk` or `/dev/cdrom` does not count: Alpine has one for whatever stick is there.

From the first write on, a fault or a power cut leaves the drive `unfinished`, and it takes another yes to go on. Only when the new file system was complete does root finish by itself. The log is `/var/log/popcan-disks.log`.

`popcan-system` waits for an order that runs before it installs or restarts anything. `popcan-clean` trims the open disks too, and moves contents together on a disk with less than 2 GiB that is given to nothing, since otherwise no new file fits there although `df` shows room.

## The engine for server apps

Server apps run in a second Podman without root, as the user `popcan-apps` (2100) with the numbers from 1000000 on. It runs only while the wish `apps` is `on`; until then there are the user, empty folders and an empty cgroup.

| Service              | What it does                                                                                                                                                                                                              |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `popcan-apps-ground` | before Podman: the user, `/var/lib/popcan-apps`, `/run/popcan-apps`, `/run/popcan-doors`, `/run/popcan-ways`, `/run/popcan-host` and the cgroup `popcan-apps` with `cpu.idle` 1 and 256 MiB of swap                       |
| `popcan-apps-fence`  | the table `inet popcan_apps`: these users reach the DNS server of `/etc/resolv.conf` and the internet, but no address of this machine, no private network and nothing over IPv6. The engine needs it: no fence, no engine |
| `popcan-apps`        | the engine itself. `popcan-wishes` starts and stops it and looks every 2 seconds whether the fence is there. It puts a missing one back, and when that fails it ends everything at once                                   |

All apps together get the machine's memory less 768 MiB, or less 2560 MiB where a phone is. `popcan-wishes` looks at that every minute, and the number stands in `/run/popcan-host/apps` for the server. Below 768 MiB the engine does not start.

`/run/popcan-apps` and `/run/popcan-doors` belong to the user an escaped app would be. No script of root may `chown`, `chmod` or read below them. The engine gives its socket the mode 660 as that user, and the group comes from the folder.

`/run/popcan-ways` is the other way round: it belongs to the server and only the group is that of the apps' user, so an escaped app can open the sockets in it and change nothing. Through them an app reaches Popcan itself.

`/etc/popcan/apps.conf` holds the settings of this engine. It keeps the machine's name and its `/etc/hosts` out of the containers. A name server that has only an IPv6 address does not work for server apps.

Before the engine starts, `popcan-apps` ends what an earlier one left in its cgroup, and Podman's pause process wherever it is. The engine joins that process, and one that somebody began by hand with `USER=root` in its environment knows only one user, so that no app could start. While a container of an app runs, nothing is ended, because its helpers are there too. Turning server apps off ends everything with `cgroup.kill` and makes the engine's cgroup anew: the kernel remembers the kill, and an engine in the same cgroup could start no container.

## Podman's socket

Podman makes its socket `0600 root:root` every time it starts: at boot, on `rc-service podman restart` and after a crash, which restarts no other service. `podman-sock` is therefore a small supervised loop that gives `/run/podman` and the socket to the `docker` group every 2 seconds and keeps the link `/var/run/docker.sock` for tools that look there. It runs after `podman` and does not need it, so a container that fails in Podman's own start does not keep the socket shut (DECISIONS 194).

The server also sees `/sys/fs/cgroup` read-only at `/run/popcan-cgroups`: only the counters there say that a process inside an app was ended for want of memory while the app went on. The whole tree is mounted, since the one of the apps exists only after their engine began.

Both engines run with `--log-level error`. Each container's `conmon` takes that level and always writes to the system log, and conmon 2.2.1 of Alpine 3.25 warns there whenever the standard input of a program is full for a moment, though it sends the rest later and nothing is lost. All that restic downloads goes through such an input ([fence](../internal/tunnel/fence/README.md)), so a restore wrote hundreds of lines and pushed the rest out of the log. Newer versions of conmon are silent about it.

The server mounts the directory, because a mounted socket file would stay the old one when Podman makes a new one, and because `/var/run/docker.sock` does not exist yet when Podman starts the containers at boot (DECISIONS 193).

`popcan-engine.conf` chooses `netavark` with `nftables`, `crun` and `k8s-file` logs beside Alpine's own `containers.conf`, and `force_port_listen`, without which Podman 6 does not listen on the TCP ports it publishes and Lima does not see them.

## Uninstall

`popcan-off` stops the server, the phone and every container they started, and takes the server's restart policy away, so that Podman does not start it at the next boot. It removes nothing, `popcan-server` turns all of it on again, and a helper refuses it.

`popcan-uninstall` removes the server and every container it started. The data, the phone's volumes, the agents' sign-in and the settings stay, and `popcan-server` brings all of it back. `popcan-uninstall --purge` removes those too, with Popcan's images, networks and files of this folder; it leaves the packages, the kernel with `psi=1`, `/etc/conf.d/podman` and `/etc/conf.d/syslog`, images the owner gave a name of his own, a data directory without a `popcan.db`, and the folder this one was unpacked to, which it names. Podman itself stays, runs and starts with the machine, and `rc_cgroup_mode` stays in `/etc/rc.conf`; it says both, and that backups in other places stay. The table `inet netavark` goes when no container is left, the group `docker` while it has no member and `/etc/containers/nodocker` while it is empty. A tunnel at Cloudflare stays there.

Both ways close the other disks and change nothing on them, and they say so. Without `--purge` the disks stay closed until `popcan-server` runs again; with it root's list of them goes too. When something still uses a disk, it says to turn the machine off before one is unplugged.

## Reaching the panel

`LISTEN=:8080` opens the panel to every network the machine is in. The cloud-init file changes that to `127.0.0.1:8080`, since a rented server is on the internet and the panel speaks plain HTTP. `popcan-server` then prints the command for a tunnel, `ssh -L 8080:127.0.0.1:8080 <user>@<machine>`. Alpine's SSH server forbids tunnels, so `root/etc/ssh/sshd_config.d/popcan.conf` allows those that start at the owner's computer.

## Logs: at most 4.5 MiB

| Log                                        | Cap                                                                                        | Size        |
| ------------------------------------------ | ------------------------------------------------------------------------------------------ | ----------- |
| Popcan's server, the phone and its sidecar | set on each container: 512 KiB                                                             | 3 × 0.5 MiB |
| copy helper, agents, skill runners         | no log                                                                                     | 0           |
| Podman's events (`/run`, in memory)        | `events_logfile_max_size` in `popcan-logs.conf`                                            | 1 MiB       |
| everything in `/var/log`                   | `popcan-logs`, every hour; busybox `syslogd` itself rotates at 200 KiB with one older file | 2 MiB       |

`popcan-logs` deletes rotated files, empties every file untouched for 3 days and then, largest first, cuts text logs to their newest 64 KiB and empties other files until all of `/var/log` fits 2 MiB. Files are emptied or cut in place, so a program that holds one open keeps writing to it. `lastlog` and `faillog` are left alone. A container the owner starts gets a cap of 1 MiB from `popcan-logs.conf` (DECISIONS 168).

`popcan-clean` removes images without a name, old temporary files and the package cache once a day and trims the disk, at the first full hour the machine is awake, because a Mac may sleep every night. The server names the images it pins `localhost/popcan/pinned:<digest>`, so they stay.

## Memory

`popcan-memory` gives zram 150 % of the memory with zstd, swappiness 180 and one page per read; there are no settings for it. The measurements behind that are in [docs/REQUIREMENTS.md](../docs/REQUIREMENTS.md) (DECISIONS 175).

## Tests

`go test ./host` runs the functions of `setup.sh` on files in a temporary directory, `popcan-server`, `popcan-uninstall` and `popcan-memory` with stubs for the programs they call, the two jobs on a folder of logs, and `podman-sock` on a socket that is replaced. `popcan-disks` runs there on drives that are files, with each reason against an erase on its own, and the server's parser reads its reports. It also checks that `popcan-uninstall` knows every kind of container the server starts. `scripts/host-disks.sh <new folder>` tries the disks in a virtual machine with real kernels and file systems: disks that are plugged, pulled, exchanged, copied and in use; run it after each change of `popcan-disks`. `scripts/host-disks.sh <new folder> <archive of the image>` does the same with the built server, by the operations of the panel: a backup of Popcan and of an app on another disk and back, a disk pulled during a copy, a restart without each disk, another kernel, "Erase everything", and a new server that comes back from the disk of the old one. With `apps` after the archive a database and a storage lie on a second disk: it is missing at the start, pulled while the database writes, taken out, forgotten and filled, the main disk is filled, and "Erase everything" leaves the files there. `scripts/host-vm.sh` boots Alpine's cloud image in QEMU with `cloud-init.yaml`; the workflow `Image` does that every night and before a release, with an update, a restart and both ways to uninstall ([docs/RELEASE.md](../docs/RELEASE.md)).
