# Install

Popcan runs on a server or virtual machine of its own with Alpine 3.25: one container for the server, beside it the phone. On a Mac the same machine runs in Lima ([below](#on-a-mac)). Other systems are not supported ([ELSEWHERE.md](ELSEWHERE.md)).

## What the phone's container protects

**Give Popcan a machine that does nothing else.** A rented server or a virtual machine of its own is enough.

The phone is Android in a container, and a container is no wall against an Android that was broken into. All its processes share the kernel of the host, and Android needs more of that kernel than most containers do: binder, its own network rules and many capabilities, `SYS_ADMIN` among them. The container is not a privileged one, and apps see none of the host's files while everything works as it should. But an app or a web page that finds a hole in Android and then a way out of the container is on the host, with everything that is there.

So keep nothing beside Popcan that you would not give to the phone's worst app: no other services, no files of your own, no keys to other machines. In a virtual machine such an attacker still has the wall of the virtual machine ahead. Install the updates of the host's kernel and of the phone, and install apps only from places you trust.

## Set up

Take a fresh server or virtual machine with Alpine 3.25 and nothing else on it, best from Alpine's cloud image named `cloudinit`; a computer without a virtual machine needs `cloudinit-metal`, which has the firmware for its hardware. It needs amd64 or arm64, 2 GiB of memory (4 recommended) and 10 GB of disk (20 recommended); [REQUIREMENTS.md](REQUIREMENTS.md) has the measurements.

The processor decides which apps the phone takes. Many apps bring code for both kinds or none at all. On amd64 the phone refuses an app that ships native code for ARM only, because the image holds no translation from ARM; on arm64 it refuses one that ships only x86 code.

- **With cloud-init:** give [host/cloud-init.yaml](../host/cloud-init.yaml) as user data when you create the machine. The panel then listens on the machine itself only; on your computer run `ssh -L 8080:127.0.0.1:8080 alpine@<address>`, leave it running and open the setup link. For a machine in your own network, leave out the line with `LISTEN`.
- **By hand**, as root:

  ```sh
  wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
  sh popcan-main/host/setup.sh
  ```

One run sets everything up. The machine restarts once by itself, because Android needs an option of the kernel that is off in Alpine. About two minutes later, on a fast connection and a fast disk, the server's setup link is in `/var/log/popcan-setup.log`, which only root can read, and on the machine's screen. Open it within 24 hours; `podman exec popcan popcan setup-link` prints a new one.

On a slow or busy disk the whole of it can take a quarter of an hour, and the phone some minutes more. The setup says every minute that it still works and which of its three steps it is at. Do not restart the machine meanwhile.

- **Commands as root:** Alpine's cloud image signs you in as `alpine`. Put `doas` before every command here that needs root, all those with `podman` and `popcan-server` among them; it asks for no password: `doas cat /var/log/popcan-setup.log`.
- **The console of a provider:** the link is on the screen (often called VNC or web console), not on a serial console, because providers often keep what is written there. With a serial console only, sign in over SSH and read the file.

As soon as the server runs, it downloads the phone's Android, about 820 MB. The phone's first start waits for that same download. A short break does not matter; when the connection stays away, Popcan tries again by itself, but mostly from the beginning.

The address of the panel, the ports, the data directory and the image are in `/etc/conf.d/popcan`. Set up by hand, the panel is open to every network of the machine: on a server with a public address, set `LISTEN=127.0.0.1:8080` and go through an SSH tunnel until you have [another way in](ACCESS.md). After a change run `popcan-server`; the data stays. What each file does is in [host/README.md](../host/README.md).

| Setting in `/etc/conf.d/popcan` | At first          | Meaning                                                                                                                                                |
| ------------------------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `LISTEN`                        | `:8080`           | address and port of the panel; `127.0.0.1:8080` opens it to this machine only                                                                          |
| `ADDRESS`                       |                   | name or address in the links Popcan prints; empty is the machine's own                                                                                 |
| `PAGES_PORT`                    | `8081`            | port of published pages, on the same address; empty closes it                                                                                          |
| `APPS_PORT`                     |                   | port of the pages of server apps, on the same address, only while server apps are on; a Cloudflare tunnel needs none; empty closes it; `8082` on a Mac |
| `APP_PORTS`                     | `8100-8163`       | ports of the server apps at home, on the same address, one for each app; no other range works; empty closes them; one that is in use closes them too   |
| `CALL_PORT`                     | `20000`           | UDP port for the sound of calls, on every address; empty closes it                                                                                     |
| `GIT_PORT`                      |                   | port for [git over SSH](#git-access-to-your-skills)                                                                                                    |
| `MACHINES_PORT`                 |                   | `20001` opens the direct way for other machines of yours (UDP); empty sends them through the panel's address, which is slower                          |
| `APP_LINK`                      | `on`              | `no-statistics` turns off statistics, `off` everything that has to do with popcan.app                                                                  |
| `MACHINE`                       | by the installer  | `mac`, `pc` or `server`: the kind of machine in the statistics; empty says nothing                                                                     |
| `DATA`                          | `/var/lib/popcan` | folder with the database, backups and files                                                                                                            |
| `IMAGE`                         | `…/popcan:main`   | image of the server                                                                                                                                    |

The panel speaks plain HTTP. Across the internet, use an SSH tunnel, a VPN, a Cloudflare tunnel or your own domain with TLS. Passkeys need HTTPS. [ACCESS.md](ACCESS.md) has the setup for Caddy, nginx and a tunnel, the check of it, and how to connect claude.ai.

The port for published pages never accepts a session and answers 404 to everything but the links you made. The sound of calls goes straight from the browser to the machine: open its UDP port in the firewall of a rented server, and set the same number in the panel when you change it (Numbers → Lines → Call connection, which also has a check).

### What Popcan sends to popcan.app

- **A request for news**, model prices and other published lists. It names no server, no version and no ID, only the program `Popcan`.
- **A question about your popcan.app ID**: its achievements and support. The first setup makes the ID by itself. It is a key with 12 words, without a name or an email address. Unlike statistics, this question is asked from the first day.
- **Statistics**, once a day and when you open Achievements, signed with that ID. They are on from the start, and nothing is sent in the first 24 hours. A batch carries a random name of the installation and its number, the version of Popcan, the processor type, the kind of machine, which server apps Popcan tests itself are installed, and rounded numbers for each day, such as which sections were opened, how long the phone was up, how many tasks, skills and chats there were, tokens for each agent and each model with a public price, whether backups were made or calls and SMS used, and which kinds of failure happened. The closed list of everything a batch may carry is in [contracts](https://github.com/popcan-app/contracts/tree/main/ingest). popcan.app works out the achievements from them.

Never in statistics: texts, names of people, chats, skills, files or phone apps, contacts, numbers, addresses, passwords, keys, error texts and the time of day. As with any request, popcan.app sees the internet address it comes from.

Settings → popcan.app shows every batch in words and as it left, turns statistics off, and asks popcan.app to delete what was sent. While they are off, nothing is counted or sent and use brings no new achievements; news and support stay.

Whoever runs the server can decide it for good in `/etc/conf.d/popcan`, also across updates: `APP_LINK=no-statistics` turns off statistics alone, `APP_LINK=off` everything above.

## Moving here from another server

You need the backup key of the old server (Backups → Backup key) and its backups, in one of two ways:

- **A file.** On the old server open Backups → Move to another server and download it. Popcan and the phone are backed up anew for it, so nothing you changed a moment ago is missing. You can also choose an earlier backup of Popcan. It ends in `.popcan` and nobody can open it without the key.
- **A place.** When the old server backs up to a NAS, a disk or S3, the new one reads them there.

Then install Popcan here, open its setup link, choose "I have a backup" and follow the page. It changes nothing before you have seen what is in the backup. In the end it asks you to turn the old server off for good (`popcan-off` there, as root) and restarts. That stops the phone too, and both stay off after a restart of the machine; `podman stop popcan` does neither. Sign in with the password of the old server.

- **A large file** takes hours over the internet. The upload goes on after a broken line, also when you come back later and choose the same file. The setup link works for 24 hours; when it ends before the upload does, print a new one with `podman exec popcan popcan setup-link` and go on there. You can also copy the file by hand, and the page then lists it: `cp server.popcan /var/lib/popcan/backups/ && chown 65532:65532 /var/lib/popcan/backups/server.popcan`. Delete it there afterwards.
- **It works only before there is an owner.** On a server that has one, restore a backup of its own.
- **The phone comes along** when you leave it chosen, in the file as in a place. It is off on the old server while its newest backup is made, and on again after that, so do not use it there any more. From a place comes the newest backup that lies there, never the one a restore made of the phone before. Here it comes back by itself after the restart, once its Android is downloaded, and stays off until you turn it on. Before it is here it cannot be turned on, because it would begin empty; "Begin with an empty phone" on the page with its copies ends the waiting. It needs about twice its size in free room for a moment. A phone from a server with another kind of processor (ARM or Intel) comes too: apps that have code only for the old one are switched off with their data until you install a file that fits. The recordings of calls stay behind too.
- **Afterwards:** point your [address](ACCESS.md) to this server; until you have opened it there, the address you brought the backup in at works too; passkeys work again as soon as it has the old one. Test a call and an SMS. Backups → Places asks whether to go on in the places of the old server; until you say so nothing is written there.

**Without Popcan**, the file is a plain tar and [restic](https://restic.net) opens it. The key goes into a text file:

```sh
tar -xf server.popcan
restic -r areas/popcan --password-file key.txt snapshots
restic -r areas/popcan --password-file key.txt restore latest --target out
```

When restic says `failed to load snapshot`, the file of one backup is broken. The others are fine: `restic list snapshots` names them all, and `restic restore <id>` brings any other one back.

## What the phone's apps reach

Apps on the phone reach the internet, and no private address: not the network the machine is in, not the machine at its own private address and not Popcan's other containers. Popcan runs in a container and cannot see which networks are around the machine, so it closes all the ranges that are kept for private networks: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10` (Tailscale among others) and `fc00::/7`. It is so from the first start, and nothing has to be set.

| Where Popcan runs         | What is closed for apps                                                                                                | What stays open |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------- | --------------- |
| Mac, or a virtual machine | the home network and the virtual machine                                                                               | nothing private |
| Server at home            | the home network with the router, and the server's own services                                                        | nothing private |
| Rented server             | the provider's private network, and the server's own services at every address the machine has itself, public ones too | nothing private |

A rented server that has its public address itself keeps apps from it, and with it from everything it serves there: the panel, published pages and other sites on the same server do not open on the phone. With some providers the machine has only a private address and they lead the public one to it. Popcan cannot see such an address, so it stays open like every other one on the internet; let services listen on `127.0.0.1` where you can. A new address counts within the hour, or after `popcan-server`.

The public address of your home stays open like every other one: apps find there what your router forwards, and with some routers the router's own page. Give that page a password.

**An app that needs something at home** (a smart home hub, a media server, a printer, your own service at a private address) says that it finds no connection, and so does the phone's browser. Give such a service an address on the internet, or open its network: in the panel under Internet → VPN → Networks closed for apps, choose "Custom". The field then holds all the ranges above, unless you entered others before; take out the one your home network is in, mostly `192.168.0.0/16`. All apps then reach everything in it, the router and a server at home among them. "None" opens all private networks.

The setting counts for all apps; there is no choice for a single one. It also counts for apps that go through a VPN, so for a company's network behind a VPN, choose "Custom" and enter what should stay closed: your home network, `10.88.0.0/16`, at which apps would find the machine itself, and on a Mac `192.168.5.0/24`, the virtual machine. The networks between the phone and its helper container stay closed whatever you choose.

## On a Mac

A Mac with Apple silicon runs the same machine in [Lima](https://lima-vm.io) 2.3 or newer. `brew install lima` installs it with [Homebrew](https://brew.sh); no other tool is needed. The virtual machine takes up to 6 GiB of memory and 4 cores. Its disk grows with what is in it, from about 3 GB up to 60 GB.

```sh
limactl start --yes --name=popcan https://raw.githubusercontent.com/popcan-app/popcan/main/host/lima.yaml
limactl shell popcan sudo cat /var/log/popcan-setup.log
```

The first command downloads Alpine's image, about 220 MB, sets the machine up and restarts it once. Lines about a connection that was closed or refused belong to that restart. It ends with `READY`. The second one prints the setup link, which opens on this Mac. The phone's Android, about 800 MB more, is downloaded from then on.

Only this Mac reaches the panel: the ports 8080, 8081, 8082, 8100 to 8163 and 20000 (UDP) are forwarded to its `localhost`. Pages you publish open at `http://pages.localhost:8081`, on this Mac only, until you set [an address](ACCESS.md) for them. The virtual machine sees no folder of the Mac.

The virtual machine does not reach programs that listen only on the Mac itself (`127.0.0.1`):

- **A proxy, VPN or filter program that listens on the Mac's `127.0.0.1` does not work for Popcan**, even when macOS is set to use it. Give the virtual machine a proxy at an address of your network instead, or let the program take the Mac's whole traffic. Lima hands the Mac's proxy on to the virtual machine, so with such a program the first start warns that the proxy "points at the host's loopback" and does not reach `READY`. When the Mac also reaches the internet without the proxy, run `limactl delete --force popcan` and start again without it:

  ```sh
  limactl start --yes --name=popcan --set '.propagateProxyEnv=false | .env={"http_proxy":"","https_proxy":""}' https://raw.githubusercontent.com/popcan-app/popcan/main/host/lima.yaml
  ```

- **A program that listens on all addresses of the Mac** is reached at the Mac's address in the home network, as from any other computer there. Popcan keeps the phone's apps away from [that network](#what-the-phones-apps-reach), but not the virtual machine itself: give such a program a password, or let it listen on `127.0.0.1`.

Working with the virtual machine:

- **Commands as root:** `limactl shell popcan sudo -i` opens a root shell in the virtual machine, where every command of this page works as written; `exit` leaves it. A single command also runs from the Mac: `limactl shell popcan sudo popcan-server` updates Popcan.
- **Stop and start:** `limactl stop popcan` and `limactl start popcan`. After a restart of the Mac it stays off until you start it; `limactl autostart enable popcan` starts it whenever you sign in to the Mac.
- **Sleep:** while the Mac sleeps, Popcan and its phone stand still. No calls, codes or messages arrive, and tasks run after the Mac wakes. The work of the night (updates of the phone and of apps) is left out when the Mac sleeps through the whole service time, so choose hours when it is awake.
- **Moving here from another server** works [as everywhere](#moving-here-from-another-server). To bring a large file in without the browser:

  ```sh
  limactl copy ~/Downloads/server.popcan popcan:/tmp/
  limactl shell popcan sudo sh -c 'mv /tmp/server.popcan /var/lib/popcan/backups/ && chown 65532:65532 /var/lib/popcan/backups/server.popcan'
  ```

- **Podman from the Mac**, for development only: whoever holds Podman's socket is root in the virtual machine. The first line lets your user open it, the second one forwards it to `~/.lima/popcan/podman.sock` while it runs.

  ```sh
  limactl shell popcan sudo sh -c 'addgroup "$SUDO_USER" docker'
  ssh -F ~/.lima/popcan/ssh.config -o ControlPath=none -N -L ~/.lima/popcan/podman.sock:/run/podman/podman.sock lima-popcan
  ```

- **Uninstall:** `limactl delete --force popcan` removes the virtual machine with everything in it.

## Update

Run `popcan-server` as root. The Popcan that runs checks first that the new image was built by Popcan, then it is downloaded and replaces the server; the data and the settings stay. When the signature does not fit, it says so and the old version goes on. When the new server does not start, the old one runs again. The phone and the apps on the server go on running; the server replaces only the helper container beside the phone.

The same run brings Popcan's own files on the machine, such as `popcan-server` itself, out of the image that was checked. They come all or not at all, and go back with the old server when the new one does not start. `/etc/conf.d/popcan` is never changed.

A version knows the signing keys of its own time. One that was not updated for very long may therefore refuse every newer one. The check can be passed over by hand, as root. Look first that `gh attestation verify oci://ghcr.io/popcan-app/popcan:latest --repo popcan-app/popcan` succeeds on a computer of yours, then run `podman pull` with the name in `IMAGE` of `/etc/conf.d/popcan`, and `popcan-server` once more: it goes on with the image that is here.

`popcan-server` does not update the phone's own system. Popcan does that itself at night, in the service time (from 03:00 unless you change it; Settings → System → Night work, "The phone's system" under "Updates at night"). To have it at once, open Phone → Android in the panel and press Update under "The phone's software". Either way the new version is downloaded while the phone runs. Then the phone is off for a few minutes: Popcan copies its data, starts it on the new version, and goes back to the old one with that copy when the phone does not come up. An update you started yourself goes on after a restart of Popcan.

Alpine under Popcan is asked for updates once a day. Popcan tells you when some of them fix known vulnerabilities and when a new kernel waits. Nothing is installed by itself: one press installs the packages while the phone goes on, and a new kernel is installed with a restart of the server, at once or when nobody uses it. When Popcan does not work with the new version, the server goes back to the one before. Only a kernel that does not start at all needs the console of your provider; [host/README.md](../host/README.md) says how. As root, `popcan-system update` and `popcan-system restart` do the same.

Three things an update does not bring. When one of them is due, Popcan tells you in the Inbox and shows the command in Settings → System, or on the page of the server when it is another one:

- a package or a service that Popcan needs and the machine lacks,
- settings of the kernel, of Podman and of the system's services, which count only after the setup or a restart of the machine,
- a machine set up before 2027-01-01. Its `popcan-server` does not know how to take files out of the image, so run the setup there once. After that the updates do it.

The setup is run again like this, as root, with `--helper` at the end on a server that helps another one:

```sh
wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
sh popcan-main/host/setup.sh
```

It installs Alpine's updates of its packages and Popcan's newer files, keeps `/etc/conf.d/popcan`, restarts the machine when the kernel is a new one, and starts the server.

## Git access to your skills

You can clone the skills to your computer, edit them in your own editor and push them back. It works over SSH on a port of its own and is off until you turn it on.

1. Publish the port: set `GIT_PORT=2222` in `/etc/conf.d/popcan` and run `popcan-server`. An empty value closes it again. The number is the same as in the panel.
2. In the panel, turn on Settings → API and MCP access → Git over SSH, and add the public key of your computer (the line of `~/.ssh/id_ed25519.pub`; `ssh-keygen -t ed25519` makes one).
3. Run the clone command the panel shows. At the first connection, compare the key of the server with the one in the panel.

Only your keys get in, and they can do nothing but clone, fetch and push this one repository. A push passes the same checks and tests as any other change; what asks for new rights waits for you in the panel. `AGENTS.md`, `tsconfig.json` and `.popcan/` in the clone are written by Popcan, so that your editor knows the types; leave them as they are.

Keep the port on your home network or behind a VPN such as WireGuard. Do not forward it on your router: to use it from elsewhere, go through the VPN. If your SSH agent holds many keys, name one for this host with `IdentitiesOnly yes` and `IdentityFile` in `~/.ssh/config`, since the server ends a connection after six wrong keys. If you change the port in the panel, publish the new one too.

## Day to day

- `podman exec popcan popcan doctor` checks the machine again.
- `podman exec popcan popcan recover-link` prints a one-time link to set a new password, and `podman exec popcan popcan setup-link` a new setup link while there is no owner.
- `podman logs popcan` shows the server log; it never contains screen content or secrets.
- [Backups](#backups) are made by themselves. Save the backup key outside the server.
- **When the server is lost**, leave the old one off for good (`popcan-off` there, if you can still reach it): two servers with the same accounts, phone and numbers work against each other. Install a new one and choose "I have a backup" on its first page: it finds the backups on your NAS, disk or S3 and opens them with the saved key ([moving](#moving-here-from-another-server)). The same key opens them with plain [restic](https://restic.net): `restic -r <place>/popcan-<name>/popcan --password-file key.txt restore latest --target out` (after starting over there may be two folders: `popcan`, which is empty and answers "wrong password", and `popcan-<four characters>`; try the other one). [Apps on the server](SERVER-APPS.md#when-the-server-is-lost) come back with a button after that, and with [other servers](SERVERS.md#the-main-server-is-lost) of yours there is more to do.
- To keep backups on another disk, mount it in a folder of `/var/lib/popcan-places` (with an entry in `/etc/fstab`), give it to the server with `chown 65532:65532`, run `popcan-server` and add the place in the panel.

## Backups

They are made into `backups` in the data directory, always encrypted, and copied to the places you add in the panel: another disk, a NAS or another computer over SFTP, or S3. A backup that lies only on this server is lost together with it.

| What            | The first one                                                                                                  | After that                                                                                   |
| --------------- | -------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| Popcan          | within minutes after you saved the backup key or added a place, once the phone is ready, or after half an hour | every day at 18:00, unless you choose another time                                           |
| The phone       | under the same conditions, once the phone has run for five minutes and nobody uses it; it is off for a moment  | every week in the service time, before updates of apps if you turn that on, and when you ask |
| Each server app | under the same conditions, ten minutes after it was installed                                                  | every day at the time of Popcan's own, before each update, and when you ask                  |

With neither a saved key nor a second place the first one waits for the ordinary time. Backups that you turned off are not made at all. The page Backups says when the first one comes, Settings → System says when something has none after a day, and a new place gets the newest backup at once. The phone's backups go to another place only when you choose it for them (Phone → Copies).

**In no backup:**

- files in shared folders of [server apps](SERVER-APPS.md#copies), for example everything in FileBrowser,
- recordings of calls,
- the sign-ins of agents that run in Popcan,
- images: the phone's Android and the programs of the apps are downloaded again,
- settings of the machine itself, such as `/etc/conf.d/popcan`.

A backup by hand of the phone waits when other work on the backups goes on, and begins by itself after it.

## Uninstall

If the machine did nothing else, delete it. Otherwise, as root:

```sh
popcan-off                 # stops the server, the phone and all they started, also after a restart; popcan-server turns them on again
popcan-uninstall           # the server and every container it started; popcan-server brings them back
popcan-uninstall --purge   # also the phone's data, external agents with their sign-in, the local speech models, the data directory, the images and Popcan's files
```

`--purge` deletes the backups in the data directory too, also those a server kept from the time it was the main one. What stays, and is yours to delete:

- `/var/lib/popcan-places` when something is in it: the disks you mounted there, with the backups on them,
- the folder `popcan-main`, where you unpacked it for the setup,
- backups in other places,
- Alpine's packages, the kernel with its option `psi=1` and the line `rc_cgroup_mode` in `/etc/rc.conf`,
- Podman, which goes on running and starts with the machine: `rc-update del podman` and `rc-service podman stop` end that.

With [several servers](SERVERS.md#remove-a-server), move away what runs there and remove the server in the panel first.

A tunnel's helper and its key go too, but the tunnel and its DNS records stay in your Cloudflare account. Disconnect the tunnel in the panel first, or delete them at Cloudflare.
