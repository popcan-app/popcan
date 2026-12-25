# folders

The work on the folders of server apps: make them with the owner their image wants, let several apps into a shared one, make the folder of a pipe, look at what is mounted, remove and measure. `popcan sidecar folders JOB` does one job in a container without a network in the apps' engine and answers in JSON.

Apps write into these folders, so every name below may be a link. Each part of a path is opened with `openat2` and no link is followed; a link in the way is `ErrLink`. Removing and measuring do not follow any either.

- An owner is a number or a name, looked up in `/etc/passwd` and `/etc/group` of the image, which is mounted and never run. Only a new or empty folder gets one.
- A shared folder gets rules (POSIX ACL) with the numbers inside, on what is there and as a default for what comes. A file an app sets to 600 itself stays closed to the others.
- `Mounted` reads what the kernel mounted in the container whose processes this one sees, and compares it with the folders themselves. Where a folder is mounted is not compared, because a link of the image can be on the way (`/var/run`).

The package compiles everywhere and works on Linux.
