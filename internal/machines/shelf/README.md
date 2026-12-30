# shelf

A place for backups on another machine of the same Popcan, at `wire.PortShelf` in the tunnel. `Server` runs on that machine and `Through` makes the way of the main one to it, a [clouds.Drive](../../backup/clouds/README.md). The files lie in `shelf` of the data folder.

What the machine with the shelf holds to, whatever the main one asks:

- It adds and reads. A file that is there is never replaced. The name of a file is the hash of what is in it, and is checked; only `config` has none.
- What the main machine deletes moves to `gone/<day>` and stays for `Stays` by the clock of this machine. Only locks go at once. No message changes that rule.
- One part in `FreePart` of its disk stays free. An object is at most 200 MiB, a note 64 KiB, and there are at most 64 notes.
- Leaving Popcan, or becoming the main machine, deletes no shelf.
- With anything on it, this machine becomes the main one only within a day after `popcan shelf allow` at the machine itself, since the main one could then delete everything.

Only the main machine reaches the port: the helper drops every other address, and the tunnel binds that address to its key.

`popcan shelf export FOLDER` at that machine writes the shelf out as a folder. A new server without a link reads it as another disk. With `--deleted` everything of the last month comes along, and the oldest of two files wins, in case somebody deleted all of it and put something else there.

**What a stolen main machine could still do**: fill the shelf up to the free part, or hide the backups until they are exported with `--deleted`. It also orders updates and server apps on the other machine, so the shelf protects against deleting and not against everything.
