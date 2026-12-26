# carry

Copies the folder of a server app or the data of the phone from one machine to another: while it is in use, and the rest once it stopped (MOD-1). It moves nothing by itself and starts no container; that is for whoever runs the job.

| Part      | Where                                                           | What                                                                                                                |
| --------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `End`     | a container on each side, `popcan sidecar carry give` or `take` | answers at `Socket` about the one folder at `Data`: measures it, runs rsync over the connection, lists and compares |
| `Carrier` | the main machine                                                | `Sizes`, `Warm`, `Last`, `Compare`; joins the two sides, counts, goes on after a cut                                |
| `Hub`     | the main machine, `wire.PortCopies`                             | takes the connections a machine of a running job lends                                                              |
| `Lend`    | the other machine                                               | keeps connections ready there and joins each that is used with the socket of its container                          |

`give` and `take` have `-socket FILE` for a socket elsewhere, and after `--` the folders of databases: only their contents are compared as a whole. An app with several folders has one `End` for each, named by `PartOf`.

`popcan sidecar carry compare [-contents] DIR DIR` names what differs between two folders of one machine.

## What each side may do

- A container has the folder, a folder for its socket and `/tmp`, no network and a read-only root. The side that gives has the folder read-only and `GiveRights`, the one that takes `TakeRights`. Never `DAC_READ_SEARCH`: under the rootful engine it opens files outside the mount by their handles. No other mount, or the promise that nothing outside the one folder is read or written is gone. Both run as user 0 inside, so that numbers of owners stay what they are in there although the machines' ranges differ.
- Which side a container is, is said when it starts, and a connection cannot change it. The first line names one of six kinds of rounds and never a path or an option; `takes` and `gives` have the options. rsync asks for its other side through `Join`, which refuses options other than those `takes` has. So a new version of rsync that wants others fails in the tests and not in a move.
- The `Hub` lets go of a machine that has no part in a running job, and a job answers only the machine it was opened for.
- What the other side says is read with limits: lines of 64 KiB, 30 differences, names quoted.

The socket has mode 660 and the group of its folder, as that of `pipe`.

## Rounds

1. `Warm` measures both sides, is `ErrRoom` when the rest does not fit with a twentieth to spare, and copies with `Streams` rsyncs at once, `link.CopyStreams` of them on a line that loses packets. There are four times as many parts as streams, so that a few large files do not leave most of them idle. The names are divided by a hash, all names of one file into the same part. It goes round again until a round moves less than `Enough`, `Rounds` times at most. With `Over`, for a side that had the folder before, a last round compares all files by content, so that `Last` does not have to.
2. `Last` needs everything stopped. Files that changed since 10 minutes before the first copy are compared by content, because a program that writes through a mapped file changes it without a new time for up to half a minute. Then one pass over everything carries what is left and deletes what is too much. At the end both sides are compared by names, kinds, modes, owners, sizes, times, links and attributes.
3. `Compare` with contents reads every file on both sides.

- `since` is `Now` of the giving side from `Sizes`, and the job writes it down before the first `Warm` begins, since a `Warm` that ended early has copied files too. 0 compares everything and is always safe; it is the answer when the taking side had a folder before the job and `Over` is not set. One from the future, after the clock was set back, counts as 0.
- Files are written in place, so names the taking side still holds as one file would overwrite each other when they no longer are. `Last` therefore first takes away all names but one of such a file there, and links again what belongs together.
- Every call can be repeated. A cut of one part ends all of them, for the next try is a new turn for every part and would wait for those that are not cut; it begins with what is there, also in the middle of a file (`--inplace`). There is no end to trying but that of the context.
- An attempt has a turn. The first connection with a new one ends all work of the old and waits for it, so that two never write to one file.
- Both sides say how a part ended, since a full disk is known only where it is.
- A disk that does not take a write or a flush is `ErrBroken` and never a cut line: the flush of a second try would succeed without the data.
- Files that come and go during `Warm` are no error, during `Last` they are `ErrPartial`.

## What arrives

Contents, holes, modes, owners by number, times to the nanosecond, symbolic links as they are, hard links, pipes, sockets, ACLs and extended attributes with `security.capability`. Not carried: `security.selinux`, which is the machine's own, device files, which are counted in `Report.LeftOut`, and `trusted.*`, which these containers cannot see.

The programs compress with LZ4, mostly for holes, which rsync sends as zeros.

## Tests

The tests with rsync need Linux, root and rsync, and run in `make it-apps`; elsewhere they are skipped. One goes through `machinetest` with losses and a cut. Fuzzed: `FuzzList`.
