# own

The program behind a storage on a server of the owner: versitygw as an app Popcan runs for itself. `App` is its name, `Plan` what runs. It goes through `run.Runtime` and not through the manager of the apps, so it is in no list.

- **The image** is the one of the project, pinned by digest, without patches of ours. `desk` brings a new one with a release of Popcan and goes back to the old one when it does not work.
- **Its network leads nowhere.** The only way in is its pipe, and Popcan alone has the key. No users, no policies, no page and no log of requests.
- **Memory:** 1 GiB at most, and beyond 512 MiB the kernel takes the file cache back. A soft limit below what the program itself needs is worse than none: it stands still without a word. Its own memory grows with the uploads at once, about 100 MiB with 64.
- Type, words and tags of a file are in its extended attributes, so the disk has to have them. `desk` tries that.
- `--fsync` writes a file to the disk before the answer. A new bucket is not covered by it, so `desk` flushes the disk after making one, and once in a while after writes.
- **The floor** is 5 GiB of free disk on the one the server starts from and 10 GiB on any other (`FloorOf`). A file sent in parts needs its size twice while it is put together.
