<!-- Made by Popcan from the files of this folder. Do not edit. -->

<img src="icon.webp" width="96" alt="">

# Papra

Keeps your papers in one quiet place, and finds each one by a word in it.

- You upload a scan, a photo or a file, and Papra reads the words in it.
- You find a paper by any word in it or by its tag.
- Rules you write give new papers their tags.
- Everyone you let in has papers of their own, and you share some with those you choose.

## First steps

1. Drag a scan, a photo or a file onto its page.
2. Make a few tags, such as Invoices. Under Tagging rules you say which new papers get one by themselves.

## Good to know

- Popcan makes your account when it installs the app. You are the administrator, and the password is in your Stash. If you type it yourself, your address in Papra is owner@example.com.
- Everyone you let in gets an account and a place for papers of their own, which the others do not see. Nobody can make an account by themselves.
- To share papers, make an organization in Papra. Under Members you invite people by address, such as maria@example.com. They accept under Invitations. You see all addresses under Users in Papra admin.
- Files in the folder for new papers come into your place Papers. Then they lie in ingestion-done, which you may empty. What it cannot take, such as a file over 25 MB, goes to ingestion-error.
- It reads scans in English. If the internet is away at the first scan, Papra starts again and the scan stays without words. Open it later and press Reprocess.

## What it may reach

- The internet: It fetches what it needs to read English when the first scan comes.
- Its own files: Your papers and the words read from them.

## What it needs

- 311 MB to download, and 1.5 GB on the disk to begin with
- A server with a processor of the type amd64

## Similar apps

- [Paperless-ngx](../paperless/README.md): Papra is smaller and gives tags by rules you write; Paperless learns from you who sent a paper and what kind it is.

## Who makes it

Papra is made by Corentin Thomasset under the licence AGPL-3.0. [Page](https://papra.app), [source](https://github.com/papra-hq/papra).

The name and the logo belong to the maker of the program. This pack only installs it and has no part in it.

## In this folder

| File | What it is |
|---|---|
| [pack.yaml](pack.yaml) | What people see in the shop |
| [compose.yaml](compose.yaml) | What runs |
| [setup.yaml](setup.yaml) | What Popcan does in the app after the start |
| [files](files) | Files the programs start with |
| [test.json](test.json) | How a machine tries it |

Version 1.
