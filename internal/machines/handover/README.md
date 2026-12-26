# handover

Moves Popcan itself, the panel with all data, from one server to another while both run (`machines.MainMover`). After a loss it is another way: `machines.MainTaker` in `internal/machines/service`.

**Not built yet**: `Mover.Move`, `Back` and `Clear` answer `ErrNotBuilt`, and `Successor` refuses every order as `unsupported`. `Turn` works.

- `Mover` runs on the main machine as a job of `server_jobs` with the thing `popcan`. The row goes along in the copy, so the new main machine ends the job.
- `Successor` is the other end, called by `internal/machines/helper` for the orders `main.*`.
- `Turn` turns the rows round: the main machine has the empty name in them. It is done once for each move, in one transaction, and leaves drafts and a phone without data alone.
- `Ground` and `Orders` are what a `Mover` needs of the machines.
- Who is the main machine is said by `internal/machines/role` alone.
