# restic

The [engine](../README.md) over the program restic: it writes the commands, reads the lines and turns the end of a run into an error of the contract. It starts nothing itself, a `Runner` does. `Version` is the one it was tried with; a new one goes through the suite first, because some answers come in words only.

- **Secrets** go into files. No argument and no variable has one (`TestEveryCommand`).
- **Folders:** `Init` makes the folder of an area and `Restore` that of its target. A folder of an area that is not there is `ErrNoArea` without a run; whether a disk is mounted is for the `Place` to say, before.
- **Runs per call:** one, except `Read` (two: the program answers a folder as an archive, so it is asked first what the name is), `Forget` when one of the snapshots is gone already, and `Check` after it found something: more runs ask an address whether it still answers and name the snapshots that need the broken packs.
- **`Look`** lists one folder with `ls`; the names go no further than the limit it was asked for.
- **Silence:** 30 seconds for calls that look or change a key, 10 minutes for the others and for `Read`, which loads the index without a word, an hour while a restore reads back what it wrote. Only something new on standard output counts: not a line that repeats itself, not a clock that moves, not a retry. An address that refuses while the program tries again is `ErrRefused` and not `ErrPlaceGone`.
- **Exit codes:** 3, 10, 11, 12 and those above 128 have a meaning. For every other one the sentences are searched, the last ones first (`fault.go`). Unknown words are `ErrFailed`. The words can have names of files in them, so an error says what to tell the owner and permits nothing.
- **Limits:** a line up to 1 MiB, longer ones are left out; the last 100 sentences about errors, 4 KiB each; an answer about keys or snapshots up to 64 MiB, more is `ErrTooLarge`. Numbers stop at the largest `int64`. Read by `FuzzLines`.
- **A run that ends over its cache** is repeated once with `--no-cache`, when it answered nothing yet: a power cut leaves empty files there, over which the program ends before it begins. The broken cache is made anew at the next run (`popcan sidecar restic`).
- **`Check`** runs without `--json`, because with it the program is silent to the end; the broken packs stand in its advice. It uses the kept cache only for an address and only when it reads no data: with the cache a damaged index or snapshot goes unseen. Check with a part of the data from time to time there.
- **`Repair`** makes the index again when the report asks for it, then takes what is whole out of the broken packs. Last it removes the snapshots whose own file cannot be read (`Lost`), without the kept cache, which would hide that; one such file keeps the program from listing, forgetting and pruning anything. It removes no other snapshot: one that stays broken is named by the next check, and `Forget` removes it.
- **`List`** answers beside `ErrDamaged` what is left when the files of some snapshots are broken. It finds them one by one, up to 32.
- **Backups** all have the host `popcan`, and the newest one before is the parent whatever folder it was read from.

What it cannot tell: the program removes a broken pack after it saved what it could read of it, also when the place refused to be read just then. Repair only right after a check, and only a place that answers.

What it does not mend: an `Init` cut between its key and its config leaves an address where `Init` says `ErrExists` and everything else `ErrNoArea`; that folder has to be emptied. The name of the first key of an area is the user of the run.
