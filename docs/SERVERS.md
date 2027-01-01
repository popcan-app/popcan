# Several servers

**This part is new, and off at first.** While it is off, the panel has no page "Servers" and everything runs on one server. It was tried on real servers, but not for months: keep backups in a second place, away from all your servers, before you rely on it.

Popcan itself runs on one server, the **main server**: the panel, Stash, agents, mail, calls and settings. Other servers **help** it. The phone and each app on the server run on whichever one you choose. A helper gets only what runs there, never your Stash or your settings.

The pages named here are under Settings → Servers. The commands are typed on a server as root (`doas` before each on Alpine's cloud image, as in [INSTALL.md](INSTALL.md#set-up)).

| Command                                                  | Where                                | What it does                                                            |
| -------------------------------------------------------- | ------------------------------------ | ----------------------------------------------------------------------- |
| `sh popcan-main/host/setup.sh --helper`                  | a fresh Alpine 3.25                  | makes it a server that helps                                            |
| `popcan-join <address> <code>`                           | a server that helps, or one replaced | joins it to your Popcan; the panel shows the line with address and code |
| `popcan-address <address>`                               | a server that helps                  | tells it where the main server is now                                   |
| `popcan-off`                                             | a main server you give up            | stops Popcan, its phone and apps for good, also after a restart         |
| `podman exec popcan popcan take-back --the-other-is-off` | the main server of before            | makes it the main one again, only when the new one is off for good      |
| `podman exec popcan popcan shelf export <folder>`        | a server that keeps backups          | writes them into a folder, for a new server                             |
| `podman exec popcan popcan shelf allow`                  | a server that keeps backups          | lets it become the main one within a day                                |
| `popcan-uninstall`, `popcan-uninstall --purge`           | any                                  | [removes Popcan](INSTALL.md#uninstall)                                  |

## Add a server

It needs Alpine 3.25 on amd64 or arm64 and nothing else on it: 4 GB of memory for apps, 8 GB for the phone, 64 GB of disk or more.

1. In the panel: **Add a server**. The page has both commands ready to copy.
2. On the new server, as root. It takes a few minutes and restarts once:

   ```sh
   wget -qO- https://github.com/popcan-app/popcan/archive/refs/heads/main.tar.gz | tar -xz popcan-main/host
   sh popcan-main/host/setup.sh --helper
   ```

3. After the restart, the line from the panel. The code works once and for a short time; show it to nobody:

   ```sh
   popcan-join http://192.168.1.20:8080 PCJ1-...
   ```

4. The server shows up in the panel within two minutes. Give it a name there. If one shows up that is not yours, remove it at once.

The new server calls the main one, so nothing has to be opened on the router of the new server. Its address for the main server has to work from there: at home that of the home network, from elsewhere an [address of your own](ACCESS.md). `MACHINES_PORT=20001` in `/etc/conf.d/popcan` of the main server opens a faster way (UDP); run `popcan-server` after the change.

The main server brings the Popcan of its helpers up to date by itself. Updates of their Alpine wait for your press, as on the main server ([Update](INSTALL.md#update)). For newer files of Popcan on the machine, run the two lines of step 2 again.

## Move the phone or an app

Open the page of the phone or of the app and choose the other server. The data is copied while it runs and once more while it stands still; only then it is off, mostly for less than a minute. It starts on the other server, and when that fails it goes on where it was.

For 7 days its page offers the way back, and says before whether anything would be lost.

When a helper is **away**, what runs there may go on, but you cannot open it. It comes back by itself with the line.

## Move Popcan itself

**Move Popcan** in Settings → Servers makes one of your other servers the main one. The phone and the apps stay where they are. Popcan is away for a few minutes at most, and the page says before what stops, which address it has afterwards and what you have to do then.

- The old server helps from then on. For 7 days, if you want, it keeps a copy for the way back.
- Backups on the disk of the old server stay there and are not moved. Add a place that both can reach first.
- Never bring back an old snapshot of the server you left. It would think that it is still the main one.
- When the new server is lost soon after the move, a fresh server made from your newest backup keeps the most. To go on with the old one as it was before the move, turn the new one off for good and run `podman exec popcan popcan take-back --the-other-is-off` on the old one.

## Backups on another server

A server that helps can be a place for backups. Popcan writes and reads there, and what it deletes stays for 30 days, whatever the main server says. A fifth of that server's disk stays free. This protects your backups when somebody gets into the main server and deletes them. It does not protect against everything, because the main server also brings updates and apps to its helpers.

- **When the main server is lost**, a new one has no line to the helper. Type on the helper `podman exec popcan popcan shelf export /var/lib/popcan-disks/<disk>/backups/<folder>`, with a new folder on a disk that is there (see [INSTALL.md](INSTALL.md)), and bring that disk to the new server as "Another disk". `--deleted` before the folder adds what was deleted in the last 30 days, for the case that somebody deleted the backups.
- **To make that server the main one**, type `podman exec popcan popcan shelf allow` on it first. The main server could then delete the backups on it.

## Remove a server

Move what runs there to another server first; the page of the server says what is left. **Remove this server** then, and as root there:

```sh
popcan-uninstall --purge
```

Look before that whether backups on its disk are still wanted: a server that was the main one keeps those it made, in `/var/lib/popcan/backups`, and `--purge` deletes them.

When a server is stolen, broken or sold, "Remove this server" on its page has a way for that too. Popcan never lets it in again. If it reaches Popcan once more, it turns off what runs there and keeps its data. Whoever has its disk may read what ran on it, so sign the phone out of your accounts from another device.

## The main server is lost

**The lost server must not run again beside the new one.** Two main servers would work with the same accounts, answer the same calls and may run the same phone and apps twice. If you can reach it, run `popcan-off` there; if not, pull its plug and leave it off. The new server tells a lost one that comes back to stop, for 30 days and at every address it is known to have had. It also leaves a note in each backup place that is not on its own disk, and a lost server that uses the same place reads it before anything starts there, and once a minute while it runs. That works only when the two can reach each other or the same place, so do not count on it. Before you use that computer for something else, erase its disk while it is not connected to your network.

You need the **backup key** and a backup in a place that is not on the lost server. Then:

1. [Set up](INSTALL.md#set-up) a fresh server, without `--helper`: a helper that is still there cannot become the main one by itself.
2. Open its setup link, choose "I have a backup", name the place, type the key and follow the page. After the restart sign in with the old password.
3. The page **Take over your other servers?** opens (Settings → Servers). Say that the old server is off and stays off, and press **Take over**. Popcan changes nothing on your other servers before that.
4. On each other server, as root. The page shows the line with the right address:

   ```sh
   popcan-address http://192.168.1.30:8080
   ```

   A server shows up within a minute. This is not needed where your Popcan has a name that leads to the new server by now, nor for a server in the same home network: it looks for the main server there by itself and finds it within a few minutes, also when your router gave the main server a new address.

5. The phone and the apps on those servers went on meanwhile and are yours again. The page lists what is not as in the backup and asks about each. What ran on the lost server is not anywhere now: **Bring back all apps** gets every app that has a copy, one after another, and **Bring it back** a single one. Older data never replaces newer data by itself: an app waits until each of your other servers came or you said that you go on without it, because one of them may have it newer. You can bring its copy back without waiting. Your answer is kept while something else still works, and carried out after that. If an app that had moved to the lost server also left older data on another one, the page shows how old both are, and you choose; until Popcan has read all copies it says so there. You can still take the older one after the copy is back.
6. Afterwards: lead your own address to the new server, sign in to the agents again, test a call, and look at Backups → Places.

What was made on the lost server after the last backup is gone.

## All servers are lost

Steps 1 to 3 are the same. The servers of the backup will never come, and Popcan waits for them until you say so: press **Go on without them** on the page for taking over. Then the phone can come back, and **Bring back all apps** on the same page brings the apps, each from its copy: [the apps after a loss](SERVER-APPS.md#when-the-server-is-lost).

## "Did another server take over?"

Your main server asks this instead of starting when its address in your network is a new one, none of your other servers answers and neither does a backup place on a NAS or in a cloud. It could be a lost server that comes back. Nothing starts until one of them answers, so turn one on. Only when you are sure that no other server took over, run this on it:

```sh
podman exec popcan popcan take-back --the-other-is-off
```

A server whose others are only turned off keeps its address and is not asked. It waits for them for a minute at most, and its page says for which. Once a backup place on a NAS or in a cloud was read and names no later server, 20 seconds are enough.

## The lost server is found again

Leave it off the network until you know what you want.

- **To use it as a helper:** make a code in the panel (Add a server) and run `popcan-join <address> <code>` there once it has stopped by itself, which its page says ("Another server took over"). The command asks first. Its old data moves to `/var/lib/popcan/replaced` and is not deleted. A server that the new one knows, because Popcan moved between the two before, comes back under its old name with its phone and its apps. Only when you use another phone by now, or the new one does not know this server, the phone here has to be deleted, with `--delete-phone` at the end. The command says so and changes nothing before that; look first whether the phone you use now has everything.
- **To go back to it:** only when the new one is off for good, with `podman exec popcan popcan take-back --the-other-is-off`.
- **Otherwise** erase its disk.
