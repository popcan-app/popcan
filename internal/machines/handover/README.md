# handover

Moves Popcan itself, the panel with all data, from one server to another while both run (`machines.MainMover`). After a loss it is another way: `machines.MainTaker` in `internal/machines/service`.

| Step      | Who does it                       | What a power cut there leaves                                                                      |
| --------- | --------------------------------- | -------------------------------------------------------------------------------------------------- |
| `check`   | `Mover`                           | nothing happened                                                                                   |
| `prepare` | `Mover`, `Successor.Ground`, root | asked again; the new server is `waits` and goes on helping                                         |
| `warm`    | `Mover`, `Successor.Fetch`        | the next pass brings what is missing                                                               |
| `freeze`  | `Mover`                           | without the role `frozen` on the disk the move is undone                                           |
| `last`    | `Old.Freeze`, `Successor.Fetch`   | copied again, up to 15 minutes after the freeze; then the old server goes on                       |
| `switch`  | `Old.Freeze` writes `given`       | before it the old server has the role, after it the new one gets it                                |
| `begin`   | `Old.Give`, `Successor.Begin`     | asked again until the new server obeys; `Place` goes on where it was, from the list in `swap.json` |
| `follow`  | `Mover` on the new server         | the old one becomes `helps` with the first order of the new term                                   |

- `Mover` runs on the main machine as a job of `server_jobs` with the thing `popcan`. The row goes along in the copy, so the new main machine ends the job. A move that is undone ends with `main.drop`; a machine that is away holds up nothing: the job ends without it and `sweep` clears its copy later.
- `Old` is the server that stands still and then gives the role. It opens no database: what it needs is in `machine/move.json`. It takes the role back by itself in two cases only: the new server says that it cannot begin, or does not within `GivesFor` (10 minutes), **and** has answered `main.drop`; or it was never asked to begin and says nothing for `AsksFor` (3 minutes, enough for a restart). Only this server can make the new term, and `asked` is in `move.json` on the disk before the first order leaves, so without it nobody can have begun or ever will. Once it was asked and says nothing the answer may be the thing that was lost. No clock can tell, so the owner is asked on the page of the old server. `Waits` tells that page which of the two it is, after 30 seconds of silence. `Off` ends the containers that must not run twice (tunnel, voice, agents, a backup) before anything is given.
- `Successor` brings the files over as many connections as a copy of an app has (`link.CopyStreams`), large ones in pieces of 8 MiB. The panel of the new server is asked for as soon as root gave it the ports, before the first copy. `State` measures a line nobody measured yet and waits up to 5 seconds for it, so the first look has a number too.
- `Successor` is also the other end, called by `internal/machines/helper` for the orders `main.*`. `coming/` holds what was brought, `gone/` what was in its place until the new server runs.
- `Place` turns the rows in the copy first and moves names after that. When the copy cannot be used or is gone, nothing was moved and the machine is `waits` again with the code `data`.
- What goes along is all of the data folder but the names in `stays`. A folder nobody thought of goes along. Copies on the disk of the old server stay there.
- `TakeBack` is the owner's word on the old server: `popcan take-back --the-other-is-off`. It works until the old data is cleared, also after a way back that failed. The other server may come to life later and take itself for the main one, so `other.json` keeps where it can be for 30 days, or until it heard (`TellOther`). The new term is above every one this server gave or heard, so whoever compares them, a helper or either server, finds the same one later. A server cut off in `begun` more than 2 minutes ago asks the others before it begins.
- `came-here.json` says that the database here came from another machine. The next start lists the backups of this machine anew then (`internal/backup`).
- `Retire` ends the server that was replaced after a loss, once it joined the new one: what is Popcan's own moves to `replaced/<time>`, the main key first, and the machine is `waits` with the code `cleared`, like any former server whose data is gone. Cut off, it goes on with the next `popcan-join`.
- `Clear` deletes that data on the owner's word, or after 7 days once the new server has a good backup. `machine.leave` with data does it too. Its own backups and `replaced/` stay.
- `Mover.sweep` looks for leftovers once a minute. A machine that was away when a move was undone still has the copy: it gets `main.drop`. After a move from A to B to C the data on A goes once C has a good backup, while that on B follows the rule above. A job that is in no row of this server, as after an older backup was restored, is left alone: its copy may be the only one. So is all old data after a loss.
- `world_test.go` has three machines with their disks. The tests cut the power at every point of a move, with a disk that keeps everything, one that forgets what was not flushed, and one that keeps only names. `flush` is the seam for that: whatever has to be on the disk goes through it.
- `Turn` turns the rows round: the main machine has the empty name in them. It is done once for each move, in one transaction, and leaves drafts and a phone without data alone.
- `Ground` and `Orders` are what a `Mover` needs of the machines.
- Who is the main machine is said by `internal/machines/role` alone.
