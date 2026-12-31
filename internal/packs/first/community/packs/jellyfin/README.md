<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Jellyfin

Plays your films and series in the browser.

- You put films and series into two shared folders, and Jellyfin shows them with pictures and descriptions.
- You go on where you stopped, also on another screen.
- Everybody in your home can have an account of their own.

## First steps

1. Put films into the shared folder Media/Films and series into Media/Series, for example with the app FileBrowser. Both have a library already.
2. Give each film a folder with its name and year, such as Paper Boats (2021). Jellyfin then finds the right picture for it.

## Good to know

- The Jellyfin apps for phones and TVs cannot sign in here yet. Use its page in the browser of your phone instead. The phone in Popcan can open it once the app has an address on the internet.

## What it may reach

- The internet: It gets pictures and descriptions of your films.
- Its own files: Its settings, its accounts and what each person watched.
- The shared folder Media: It plays the films, series and music in it. It can delete them when you tell it to.

## What it needs

- 752 MB to download, and 5 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Who makes it

Jellyfin is made by the Jellyfin project under the licence GPL-2.0. [Page](https://jellyfin.org), [source](https://github.com/jellyfin/jellyfin).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [test.json](test.json) | How a machine tries it |

Version 3.
