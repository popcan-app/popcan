# disks

The disks of the machines Popcan runs on: which there are, how they are, what lies on them, and the owner's orders. The work itself is done by root with `popcan-disks`; both files between root and the server are described in [host](../../host/README.md#disks) and have examples in `host/testdata/disks`, which the tests of both sides read.

The main disk is the one the server starts from, and its id is empty. Every other disk stands alone with a file system of its own, whose id is the id of the disk.

## Guarantees

- `Parse` reads the report of root line by line, 256 KiB at most, and passes over every line in another form. What it answers always passes the check of `wire.Facts`. Words of a disk lose control characters and marks of direction; they are only shown.
- A word root says that this version does not know never looks harmless: an unknown state is `unknown`, unknown contents are `unknown` and not `empty`, an unknown end is `failed`.
- Everything but the list is for the owner's own session. `erase`, `use`, `close` and `forget` want a recent sign-in. A token gets the list without prints, serial numbers, makers, labels, names of files and the drive that is open to look at (`forOthers`).
- No tool of an agent orders anything here. The one tool there is, `disks`, only reads, and has no words of a drive.
- An order is written down before root hears it, with its number, who gave it and what the owner saw of the drive. Root's code ends it. Without an answer it is `lost` after 2 minutes here and 5 minutes on another machine, but never while that machine is away.
- Before an erase the server checks that the print is in the newest report of a machine that is there, that the drive is neither used, listed nor one of two alike, that it is as empty as it was shown, and what the owner typed. Root checks the drive once more.
- What is told is told once, until it no longer holds: `disks.told` has what was said of a disk, rows of `disk_health` with the key `main:<machine>` what was said of a main disk, and those with `seen:<sum>` which drives were announced. A disk that needs replacing is told again after a week. A notice has no words of a drive, only its size and the owner's names.

## Health

`ParseHealth` reads what smartctl said, 256 KiB at most. A drive is known by maker, model and serial number together; one without a number, or two with the same one, have no history. Damaged places, faults of the cable and the like count by how much they grew in a week, so an old drive that is as it always was is `fine`. A drive that says itself that it fails is `soon` at once. Faults of the file system and lost connections come from root's report.

## For the rest of Popcan

- `Ready` before anything is read or written on another disk. It asks the kernel and the mark on the disk, since a folder alone proves nothing, and answers the folder of the disk.
- `Rooms` where somebody chooses a disk: every disk of every server, with the reason one cannot be taken. Closed disks and those that come and go are left out. What is free on a disk of this server is the smaller of what root said and what its file system says now (`Options.Left`); root looks every 30 seconds while little is left. [rooms](rooms/README.md) makes the list for an app or for files out of it.
- `Eyes` for a process without a database, such as the helper on another machine: which disks are there now, seen the same way as `Ready`.
- `UsedBy` before a disk is taken out. Each part that keeps something on disks gives a `Holder`; an error of one keeps the disk in.
- `SharesDrive` instead of comparing devices: two parts of one drive are lost together. When it does not know, the answer is yes.
- `Erasing` before a restart or an update of a machine. What cannot be read counts as an erase.
- An order ends later: every call answers a `DiskOrder`, and the list has the last one of each server. While it has no code no other is taken.
