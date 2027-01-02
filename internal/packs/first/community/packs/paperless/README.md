<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Paperless-ngx

Reads your scanned papers, so that you find each one by a word in it.

- You upload a scan or a photo of a paper, and Paperless reads the words in it.
- It sorts papers by sender, date and kind, and learns from what you correct.
- You find a paper by any word in it.
- Everyone you let in signs in with their Popcan.

## First steps

1. Drag a scan or a photo of a paper onto its page.
2. Give your first papers a sender and a kind. Paperless then suggests both for new ones.

## Good to know

- Popcan makes your account when it installs the app. You are the administrator, and the password is in your Stash.
- Whoever you let in joins the group People. It may see, add and change papers, but not delete them. You change that under Users & Groups.
- A paper you upload belongs to you, and the others do not see it. Open it, then Permissions, and give it to the group People or leave the owner empty.
- The people you let in have no password for it. If the sign-in with Popcan ever fails, you still get in with yours, and they have to wait. With that sign-in the app cannot move to another server.
- It writes to your Popcan about each new paper. The workflow named Popcan does that, and you can switch it off in the app.

## What it may reach

- The internet: It gets papers from a mailbox when you add one.
- Its own files: Your papers and the words read from them.

## What it needs

- 988 MB to download, and 4 GB on the disk to begin with
- Any usual server (amd64 or arm64)

## Similar apps

- [Papra](../papra/README.md): Paperless learns from you who sent a paper and what kind it is; Papra is smaller and gives tags by rules you write.

## Who makes it

Paperless-ngx is made by the Paperless-ngx project under the licence GPL-3.0. [Page](https://docs.paperless-ngx.com), [source](https://github.com/paperless-ngx/paperless-ngx).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [test.json](test.json) | How a machine tries it |

Version 5.
