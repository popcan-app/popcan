# move

Moves a bucket to another storage while its app goes on: look, copy, compare, wait, switch, seven days to go back, cleaning. Its state is the table `storage_moves`; the names that changed are a small database of its own for each move (`Options.Dir`), which is in no backup and goes with the move.

- `move.go` is the service, `job.go` the work on one move, `copy.go` one file, `switch.go` the moment of the switch, `back.go` the seven days and the way back, `look.go` the plan, `clean.go` what is deleted, `table.go` the list of names.
- **A name goes on the list before its write is sent**, and comes off only when a copy began and ended without another write of it. Every step can be done again after a stop.
- **A list of a storage is only a hint.** A file is deleted on the new side only after the old one was asked for it and its bucket answers.
- **A write nobody answered may still happen.** Its name waits ten minutes (`settle`) and is copied again. The same wait holds after each start, and before the first list of an outside storage is believed.
- **After a stop that was not clean both sides are compared as a whole** before a switch.
- **A move deletes only what it wrote** (`ours.go`). A name is noted before its write is sent to the new side, with its fingerprint and size after the answer. A stopped move keeps its list until its files are gone, asks for each file and leaves one that differs; a name whose write had no answer counts as its own. The same holds for uploads in parts, and the bucket goes only when Popcan made it and it is empty. A list that is lost deletes nothing: the row ends with the code `not-trusted`.
- A file only the new side has stays during the copy too. When the list began anew on the way, it may be one the app deleted, so the move stands with `not-trusted`.
- **The first write of a name must not meet a file** (`first.go`), where the storage knows `If-None-Match`. A refused one lets the move stand with `not-trusted` and the name, and the next try only asks whether the file is gone. A write that was refused because the storage did it twice by itself is told by its content. A name that may have been written before has no condition, and neither has any name once the list is a new one or the machine went down while it was open.
- The old side after a switch is wiped as a whole when the owner asks for it, and a way back deletes there what the app no longer has. While the bucket is closed no old files are deleted, since they may be the ones that count.
- Outside `Hold` nothing keeps the app waiting. A switch that takes longer than the hold is called off, and the app goes on at the old side.
- Tests run the real desk and gate over two storages in memory that fall silent, answer late and show old lists, and over two `versitygw` that are killed on the way. `Mover.step` cuts the work at a step.
