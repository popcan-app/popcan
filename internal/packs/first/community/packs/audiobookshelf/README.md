<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Audiobookshelf

Plays your audiobooks and podcasts, and remembers where you stopped.

- You put books and podcasts into the shared folders, and they appear on the shelf.
- Both folders have a library from the start.
- Everyone you let in signs in with their Popcan and has their own place in each book.
- It can fetch new episodes of a podcast by itself.

## First steps

1. Upload a book on its page, or put it into the shared folder Media/Audiobooks, one folder for each book.
2. For a podcast open the library Podcasts, look for the name of the show and add it.

## Good to know

- Popcan makes your account when it installs the app. You are the administrator, and the password is in your Stash.
- The people you let in need no password for it. If the sign-in with Popcan ever fails, you still get in with yours, and they have to wait.
- Libraries and accounts you make in the app stay. But an account with the name of somebody you let in later loses its password, so give yours another name.
- While people sign in with their Popcan, the app cannot be moved to another server.
- It writes to your Popcan about new episodes, failed backups and podcasts it cannot read. You can change that in its settings, under Notifications.
- The Audiobookshelf apps for phones cannot sign in here yet. Use its page in the browser of your phone instead. The phone in Popcan can open it once the app has an address on the internet.

## What it may reach

- The internet: It gets covers, descriptions and new episodes.
- Its own files: Its settings, covers and your place in each book.
- The shared folder Media/Audiobooks: It plays the books in it, and puts those there that you upload.
- The shared folder Media/Podcasts: It keeps the episodes there that it fetches.

## What it needs

- 153 MB to download, and 1 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Who makes it

Audiobookshelf is made by advplyr under the licence GPL-3.0. [Page](https://www.audiobookshelf.org), [source](https://github.com/audiobookshelf/audiobookshelf).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [test.json](test.json) | How a machine tries it |

Version 5.
