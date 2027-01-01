# rooms

The form in which the disks of all servers are offered when an app is installed or a storage is made, and the rules for the suggestion. It does no I/O. `disks.Service.Rooms` makes the list; `Offer` gives it to the panel.

- `Offer` is nil while no server has a further disk, so that an owner with one disk is never asked.
- A disk with `Why` cannot be chosen. `Low` and `Failing` are said beside it and forbid nothing, but such a disk is not suggested while there is another.
- An app is suggested to go to the disk the server starts from, files to the disk the owner named for large files. A disk for backups is suggested only when nothing else takes anything.
- The list is as fresh as the last report of root. Whoever writes to a disk asks the machine itself once more.
