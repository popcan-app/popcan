<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Nextcloud

Keeps your files, calendars and contacts, and opens them in any browser.

- You put files on its page and open them on any computer or phone, in the browser.
- You can add a calendar and a list of contacts to it.
- Everyone you let in signs in with their Popcan and has their own files. You share a file or a folder with them.

## First steps

1. Drag files from your computer onto the page Files.
2. For a calendar or contacts press your picture, open Apps and add them there.

## Good to know

- Popcan makes your account when it installs the app. You are the administrator, and the password is in your Stash.
- The people you let in have no password for it. If the sign-in with Popcan ever fails, you still get in with yours, and they have to wait. With that sign-in the app cannot move to another server.
- Popcan adds the app OpenID Connect user backend from the store of Nextcloud. Leave it on.
- Nextcloud may ask addresses inside your network now, as it has to ask Popcan. Popcan itself still keeps it away from your other devices.
- Its mail stays in your Popcan and reaches nobody else. To share with somebody outside, send them the link yourself.
- The Nextcloud apps for phones and computers cannot sign in here yet. Use its page in the browser of your phone instead. The phone in Popcan can open it once the app has an address on the internet.

## What it may reach

- The internet: It fetches the apps you add inside it, and looks for new versions of itself.
- Its own files: Your files, calendars and contacts.

## What it needs

- 518 MB to download, and 3 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Who makes it

Nextcloud is made by Nextcloud GmbH and its community under the licence AGPL-3.0. [Page](https://nextcloud.com), [source](https://github.com/nextcloud/server).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [test.json](test.json) | How a machine tries it |

Version 5.
