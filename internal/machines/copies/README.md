# machines/copies

The backups of a phone on another machine. They lie where those of a phone here do: in the area of this server first, then in the places. Only that area is open to the other machine, and only while it works on it.

## The door

`Door` answers the protocol of restic's REST server at `wire.PortBackups` in the tunnel. Without a `Run` it refuses everything. `Open` lets one machine into one folder until `Close`; the path begins with the id of the run, and the address in the tunnel, which WireGuard binds to the machine's key, has to be that machine's. The tunnel lets a machine come to that port only with the phone on it or while it has a run (`Expects`).

- It reads the area, since the program has to know what is there already.
- It adds data, indexes and exactly one snapshot, and with `write` off only locks. A name is the hash of the content and is checked. What is there is never replaced; the same file again is no error, because the answer to the first may have been lost.
- It deletes the locks of its own run and nothing else. Config and keys are read only.
- A file is at most 200 MiB (16 MiB a snapshot, 64 KiB a lock). 1 GiB of the disk always stays free, also when many files come at the same time, and a request that moves nothing for 2 minutes ends. 32 requests are answered at once.
- A file is written beside the area's own ones and moved in when it is whole and synced. After `Close` nothing moves in or out any more, and locks and halves go.

`Local` is a listener without a port for whoever is on this machine: the copies of server apps come through it, from the address `Here`, with the same rights as those from elsewhere.

## The engine

`Look` goes to the engine of this server.

`SaveBy` and `BringBy` (`engine.Visits`) are the runs below for any `engine.Visitor`: the machine of a phone, or the runtime of a server app here or there.

`Engine` is another `engine.Engine` for everything but volumes named by `remote.Volume`.

- **A run** gets a key of its own with a password that is made for it. The key goes after the run; one that a stop left behind goes before the next.
- **Backup** believes nothing the machine says: the snapshot is the one the door saw, it has to carry the ordered tags and time, and what the area grew by is counted here. Only files, size and unread files are the machine's word. When the order fails, or its end is not known, the snapshot is removed. The data it brought stays until the next prune. The next try sends most of it again, since restic finds only what an index names, and writes that late.
- **Restore** opens the area to read. A backup in a place elsewhere is copied into `Scratch` first, so the machine never gets the keys of a place.
- An error of the machine is `engine.ErrElsewhere` beside what it was: it says nothing about the area, so its place is not marked. A full disk here is a plain `ErrNoSpace`.

A cut of the line of up to 10 minutes is waited out by both sides. A restart of the other machine ends the run as interrupted. After a restart of this one the door knows no run, so the other machine's run ends by itself.

**What that machine could do** if somebody else had it: read the backups of the phone during a run, keep what opens them, and add useless data up to the free room. It reaches no other area, no key of a place, and replaces no file that is there.

The door cannot see what is in a file, since all of them are encrypted. An index that lies can therefore hide good data or let the next prune of this area drop it, and a broken one keeps the area from being read until it is mended. Copies in places elsewhere have an index of their own, and every piece is compared with its hash on the way there.

`copies_test.go` runs real restic through the door. `internal/machines/machinetest` has the same through the tunnel, with a cut at each point.
