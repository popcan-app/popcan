# release/watch

Says which version of Popcan runs and which one is newer (`release-get`, scope `settings.read`; `release-look`, scope `settings.write`).

- It looks five minutes after the start and then once a day, or after an hour when the registry did not answer. `Status` asks no network.
- A release looks for the next release, a build of `main` for the newest build of `main`. For a server the owner built it looks for nothing.
- What it names has a signature that fits ([signed](../signed/README.md)). When the newest one does not, `problem` says `signature` and `next` is absent. When the registry is away, what was known stays.
- It fetches and installs nothing. `popcan-server` on the machine does (host/README.md), with a check of its own.
