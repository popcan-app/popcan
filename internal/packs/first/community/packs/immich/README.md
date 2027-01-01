<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Immich

Keeps your photos and videos, and finds them by place, face or what is in them.

- You add photos and videos on its page. The Immich app on a phone can send new ones by itself.
- You find a picture by day, by place, by a face, or by typing what is in it.
- Everyone you let in signs in with their Popcan and has their own photos. Albums can be shared.

## What you can switch on and off

| | What it does | At first | Program |
|---|---|---|---|
| Find people and things | Finds faces, and pictures by what is in them. Fetches 3 GB more when it is first used. | on |  |

## First steps

1. Drag photos and videos from your computer onto its page, or press Upload.

## Good to know

- Popcan makes your account when it installs the app. You are the administrator, and the password is in your Stash.
- The people you let in need no password for it. If the sign-in with Popcan ever fails, you still get in with yours, and they have to wait. With that sign-in the app cannot move to another server.
- The Immich app on a phone asks for an email and a password. For somebody you let in, set a password under Administration, Users. Their email stands there too.
- Faces are switched on and off here, not in Immich. Switched on later, it looks at new photos only. For the old ones start Smart Search and Face Detection under Administration, Job Queues.
- Its mail stays in your Popcan and reaches nobody else. You see there what it writes to the people you let in, too.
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
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [test.json](test.json) | How a machine tries it |

Version 7.
