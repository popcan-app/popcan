# disks

The disks of the machines Popcan runs on: which there are, how they are, what lies on them, and the owner's orders. The work itself is done by root with `popcan-disks`; both files between root and the server are described in [host](../../host/README.md#disks) and have examples in `host/testdata/disks`, which the tests of both sides read.

The main disk is the one the server starts from, and its id is empty. Every other disk stands alone with a file system of its own, whose id is the id of the disk.

**Not built yet:** `Service` answers `ErrNotBuilt`, and nothing reads the health files yet. What is here is the contract: the types of the API, the reading of the report, what the owner types before an erase, and who may call what.

## Guarantees

- `Parse` reads the report of root line by line, 256 KiB at most, and passes over every line in another form. What it answers always passes the check of `wire.Facts`. Words of a disk lose control characters and marks of direction; they are only shown.
- A word root says that this version does not know never looks harmless: an unknown state is `unknown`, unknown contents are `unknown` and not `empty`, an unknown end is `failed`.
- Everything but the list is for the owner's own session. `erase`, `use`, `close` and `forget` want a recent sign-in. A token gets the list without prints, serial numbers, makers, labels, names of files and the drive that is open to look at (`forOthers`).
- No tool of an agent orders anything here.

## For the rest of Popcan

- `Ready` before anything is read or written on another disk. It answers the folder of the disk.
- `UsedBy` before a disk is taken out. Each part that keeps something on disks gives a `Holder`; an error of one keeps the disk in.
- `SharesDrive` instead of comparing devices: two parts of one drive are lost together. When it does not know, the answer is yes.
- An order ends later: every call answers a `DiskOrder`, and the list has the last one of each server. While it has no code no other is taken.
