# coldmem

Moves memory of the phone that nobody touches to the host's zram once the phone is left alone, so that the RAM is free for everything else. The server decides when, a container of its own does it, and the phone knows nothing of it: no call of the device API, no file and no setting (DECISIONS 447).

## When (`Keeper`)

- One pass after the phone was needed and then not for 5 minutes (`After`). Then nothing more until it was needed again: `Quiet` is false for whatever needs the phone, and only that makes a new pass due. Popcan's own polls of the phone do not count, nor does a phone that is only left on.
- `Quiet` is asked every 10 seconds and before each step. It must ask neither the phone nor the engine. `Calm` may, and is asked once before a pass.
- A pass is at most 96 steps of 16 MiB (1.5 GiB), half a second apart. Before each step `Quiet` and `Events` are asked again, and anything at all ends the pass (`stopped`). What is left is taken 5 minutes after the phone is left alone again.
- `whole` and `nothing` (nothing cold is left, or zram is half full) are done until the next use, and so is an engine that fails. `pressure` is tried again after 5 minutes. `unsupported` is done until the next use too, since zram may come later, and is logged once.

A phone somebody reaches past Popcan is not a phone in use: the keeper knows only what goes through the server.

## A phone with a limit of memory (`Share`)

- It may fill zram up to half of its limit, and never more than half of zram. Compressed pages lie outside the limit, so this is what the limit gives away at worst, with pages that do not get smaller at all.
- The limit is for memory and swap apart in cgroup v2, so a pass works for such a phone as for any other. It ends with `nothing` when the share is full.

## How (`Serve`, `popcan sidecar cold`)

- One line in is one step, one line of JSON out is its answer. It ends with its input, so a pass never outlives the server that asked for it.
- A step writes `16777216 swappiness=max` to `memory.reclaim` of the phone's cgroup. That word, new in Linux 6.16, takes anonymous memory alone and never pages of files. A kernel that does not know it refuses the line, and the pass is over: there is no second way.
- Before each step it reads `/proc/swaps` and `/proc/pressure/memory`. Without swap, with any swap that is not zram, and without figures of pressure it does nothing. From half of zram in use on it stops, because with zram full the kernel would take pages of files. When something waited for memory for more than 10 % of the last ten seconds it stops too.
- The file is written with plain system calls. Go's `os.File` takes the `EAGAIN` of this file for "wait until it can be written" and never returns.
