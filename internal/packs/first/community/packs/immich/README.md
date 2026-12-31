<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Immich

Keeps your photos and videos, and finds them by place, face or what is in them.

- You add photos and videos on its page. The Immich app on a phone can send new ones by itself.
- You find a picture by day, by place, by a face, or by typing what is in it.
- Albums can be shared with the people in your home.

## What you can switch on and off

| | What it does | At first | Program |
|---|---|---|---|
| Find people and things | Finds faces, and pictures by what is in them. Fetches 3 GB more when it is first used. | on |  |

## First steps

1. Drag photos and videos from your computer onto its page, or press Upload.

## Good to know

- Face recognition is switched here, not in the settings of Immich.
- Switched on later, it looks only at new photos. For the old ones start Smart Search and Face Detection once under Administration, Job Queues.
- The Immich app gets in with a key for your device. Before you sign in there, open Settings, Advanced, Custom proxy headers, and enter the header and the key. Then enter the address and sign in.

## What it may reach

- The internet: It fetches once what it needs to recognise faces and things, and looks for new versions of itself.
- Its own files: Your photos, videos and albums. Before you remove the app, Popcan asks what to do with them.

## What it needs

- 1.2 GB to download with everything on, and 7 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Who makes it

Immich is made by the Immich team under the licence AGPL-3.0. [Page](https://immich.app), [source](https://github.com/immich-app/immich).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs, and what can be switched on and off |
| [test.json](test.json) | How a machine tries it |

Version 5.
