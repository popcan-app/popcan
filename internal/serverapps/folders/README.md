# folders

The work on the folders of server apps: make them with the owner their image wants, let several apps into a shared one, make the folder of a pipe, look at what is mounted, remove and measure. `popcan sidecar folders JOB` does one job in a container without a network in the apps' engine and answers in JSON.

Apps write into these folders, so every name below may be a link. Each part of a path is opened with `openat2` and no link is followed; a link in the way is `ErrLink`. Removing and measuring do not follow any either.

- An owner is a number or a name, looked up in `/etc/passwd` and `/etc/group` of the image, which is mounted and never run. Only a new or empty folder gets one.
- A shared folder that is made below another one gets the owner and the rules of that one, whoever asks for it first. One that is there gets them once, and only while its owner and mode are still those Popcan makes; the mark `user.popcan.opened` says that it had its turn, so what the owner of the server changes afterwards stays.
- A shared folder gets rules (POSIX ACL) with the numbers inside, on what is there and as a default for what comes. A file an app sets to 600 itself stays closed to the others, and so does one it sets to 644 to their writing. Everybody else gets what the rules give at most, because an image may start as root and go on as another number, which nobody knows before.
- `Look` says what an image has at a place: a folder, a file or nothing, and the names of its users. `Seed` fills an empty folder from there or from a volume, with owners, rights, times, links and attributes. It works beside the folder and renames, so a cut leaves it empty and never half full.
- `Hand` writes a file under a hidden name (`HandedPrefix`), gives it the owner of the folder and mode 664 and renames it when it is whole, never over another file (`HandName` cleans the name, a taken one gets a number). What a cut left is removed by a later one after an hour. `Handed` waits until the file is gone from there.
- `Erase` empties the data of all apps and all shared folders.
- `Device` is the file system the folders of the apps have to lie on; another one, or none, is `ErrAway` before anything else is done.
- `Mounted` reads what the kernel mounted in the container whose processes this one sees, and compares it with the folders themselves. Where a folder is mounted is not compared, because a link of the image can be on the way (`/var/run`).

The package compiles everywhere and works on Linux.
