<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Films and series

Looks for the films and series you want, fetches them and puts them in order.

- You add a series, and new episodes come by themselves.
- You add a film, and it comes once there is a good copy.
- Everything lands in a folder of its own, by series and by film.
- Popcan joins the programs with each other, so you enter no keys.

## What you can switch on and off

| | What it does | At first | Program |
|---|---|---|---|
| Series | Looks for new episodes and puts them in order. | on | Sonarr |
| Films | Looks for films and puts them in order. | on | Radarr |
| Torrents | Downloads for free from other people. They can see the internet address of your home. | off | qBittorrent |
| Usenet | Downloads from Usenet, a network of file servers. You need an account there, usually paid. | off | SABnzbd |

Series needs Torrents or Usenet. Films needs Torrents or Usenet.
Always there: Search sources (Prowlarr).

## First steps

1. Open Search sources and add the places where it should look. None come with it, so nothing is found before you do.
2. If you chose Usenet, open Usenet and enter the account you have with a Usenet provider.
3. Open Series or Films, look for a title and add it.

## Good to know

- You answer for what you fetch. Fetch only what you may have.
- A VPN, which would hide the address of your home, is not possible for this app yet.
- The programs come packed by LinuxServer.io, not by their makers.
- It writes to your Popcan when something has arrived, needs you or does not work. You can change that in each program, under Settings, Connect. In Search sources it is under Settings, Notifications.
- It has no accounts of its own. Whoever you let in can change everything in it. At first that is only you.

## What it may reach

- The internet: It asks the search sources you add, gets pictures and descriptions, and fetches what you chose. Torrents also sends what you fetched to others.
- Its own files: Its settings, its keys and the list of what you want.
- The shared folder Media: Films land in its folder Films, series in Series. It could change everything else in Media too.
- The shared folder Media/Downloads: Downloads arrive here. Torrents stay while you share them with others, and take no room twice.

## What it needs

- 442 MB to download with everything on, and 2 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Goes well with

- [Jellyfin](../jellyfin/README.md): Plays what has arrived, on every screen.

## Who makes it

| Program | Made by | Licence | |
|---|---|---|---|
| Prowlarr | Servarr | GPL-3.0 | [Page](https://prowlarr.com), [source](https://github.com/Prowlarr/Prowlarr) |
| Sonarr | Sonarr | GPL-3.0 | [Page](https://sonarr.tv), [source](https://github.com/Sonarr/Sonarr) |
| Radarr | Servarr | GPL-3.0 | [Page](https://radarr.video), [source](https://github.com/Radarr/Radarr) |
| qBittorrent | qBittorrent | GPL-3.0-or-later | [Page](https://www.qbittorrent.org), [source](https://github.com/qbittorrent/qBittorrent) |
| SABnzbd | SABnzbd | GPL-2.0-or-later | [Page](https://sabnzbd.org), [source](https://github.com/sabnzbd/sabnzbd) |

The names and logos belong to the makers of the programs. This pack only installs them and has no part in them.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs, and what can be switched on and off |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [files](files) | Files the programs start with |
| [test.json](test.json) | How a machine tries it |

Version 2.
