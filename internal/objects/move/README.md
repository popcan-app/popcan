# move

Moves a bucket to another storage while its app goes on: look, copy, compare, wait, switch, seven days to go back, cleaning. Its state is the table `storage_moves`; the names that changed are a small database of its own for each move (`Options.Dir`), which is in no backup and goes with the move.

- `move.go` is the service, `job.go` the work on one move, `copy.go` one file, `switch.go` the moment of the switch, `back.go` the seven days and the way back, `look.go` the plan, `clean.go` what is deleted, `table.go` the list of names.
- **A name goes on the list before its write is sent**, and comes off only when a copy began and ended without another write of it. Every step can be done again after a stop.
- **A list of a storage is only a hint.** A file is deleted on the new side only after the old one was asked for it and its bucket answers.
- **A write nobody answered may still happen.** Its name waits ten minutes (`settle`) and is copied again. The same wait holds after each start, and before the first list of an outside storage is believed.
- **After a stop that was not clean both sides are compared as a whole** before a switch.
- **A move deletes only what it brought.** It counts the new side as its own once that was empty as copying began. While the bucket is closed no old files are deleted, since they may be the ones that count.
- Outside `Hold` nothing keeps the app waiting. A switch that takes longer than the hold is called off, and the app goes on at the old side.
- Tests run the real desk and gate over two storages in memory that fall silent, answer late and show old lists, and over two `versitygw` that are killed on the way. `Mover.step` cuts the work at a step.
