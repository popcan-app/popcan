# gitssh

Git over SSH to the workspace of skills, for the owner's own computer (DECISIONS 155). It speaks SSH and git's protocol version 0; what is served and what a push may do is behind `Repository`, which `internal/skills` implements.

## Guarantees

- Off by default. `Access` follows the settings `git.ssh` and `git.port` and starts or stops the listener; turning it on asks the owner for a fresh sign-in. `State` says whether it runs, and the fingerprint to compare.
- Only the owner's public keys get in: Ed25519, ECDSA, their security key kinds, and RSA of 2048 bits or more. No passwords, certificates, options or DSA; at most 20 keys. Removing a key ends its connections.
- A connection runs one command, `git-upload-pack` or `git-receive-pack` of `/workspace.git`, parsed by one pattern and never given to a shell. No terminal, environment, subsystem or forwarding. `ssh` without a command gets one line saying the key works.
- Only `refs/heads/main` is served and taken. Deleting, tags, other branches and a push from an old main are refused before a pack is read; a rewritten history is refused by `Repository`.
- Limits (`Limits`): 8 connections that signed in and 16 that have not, where a new one takes the place of the oldest; 60 new ones and 20 failed sign-ins per address and minute, 10 s for the handshake, 1 minute without traffic, 20 minutes in all, 256 KiB per request, and those of `gitpack` for what is pushed.
- Text for the client goes through `printable`, so nothing from a pushed file can move the terminal's cursor. A `Refusal` is shown as it is; any other error is logged and reads as a failure of the server.
- The host key is Ed25519, made at the first start, sealed in the Stash and private. It is made again only when the owner deletes it there.

## HTTP

`git-access`, `git-keys-add` (fresh sign-in), `git-keys-delete`: the owner only.

## Tests

`wire_test.go` and `server_test.go` use an SSH client in the process; `internal/skills/push_test.go` drives the real `git` and `ssh` of the machine. `FuzzCommand`, `FuzzFetch`, `FuzzPush` and `FuzzParseKey` cover what a client sends.
