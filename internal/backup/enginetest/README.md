# enginetest

The conformance suite of [internal/backup/engine](../engine/README.md) and its fake in memory.

`Run(t, factory)` checks an engine. A `Fixture` names areas that are not made yet and knows how to lose a file of data, to change a byte in one and to lose a key file. A case is a function in `suite.go` with a line in `Run`; it holds for every engine, so what only the fake or only the real program can do is tested beside that.

`Trip(t, engine, area)` makes, fills, checks and restores one area, for whatever stands between an engine and a place.

`NewFake` keeps areas, keys and snapshots in memory, reads sources and writes targets for real, and runs the command of a dump. Its switches:

| Switch                 | What happens                                                                                   |
| ---------------------- | ---------------------------------------------------------------------------------------------- |
| `Fail(area, op, err)`  | the call answers `err` until it is set to nil; `ErrPartly` of a backup comes with its snapshot |
| `StopBefore(n)`        | the nth call from now is cut: its lock stays, a restore, a copy or a removal is half done      |
| `StopAfter(n)`         | the nth call did its work and could not say so                                                 |
| `Start()`              | after a stop every call is interrupted until this, as for a server that is down                |
| `Hold(area)`           | calls wait until release or the end of their context                                           |
| `LoseKey(area, id)`    | a key file is gone until `back`                                                                |
| `Damage(area)`         | the largest data is missing; every check finds it                                              |
| `Rot(area)`            | the largest data has a changed byte; only a check that reads its part finds it                 |
| `Volume(name, folder)` | a folder stands for a volume                                                                   |
| `Calls()`              | the calls so far                                                                               |

An area is told apart by its folder or address, a switch by the area's name. The fake keeps modes, times and links of files; owners, attributes, hard links and holes it does not. A backup does not mend data that is missing before `Repair`, as with the real program.

## With the real program

`Local` is a `Runner` that starts the program as a process of this user: TERM, after 10 seconds KILL, for the whole group of processes; `Kill` ends a run without a warning. It has the whole network and holds nobody to a read-only mount, so what a container guarantees is tested with the container.

`Program(t, version)` finds restic of exactly that version in `PATH` (`mise.toml` pins it with its checksum). Without it the test is skipped, and fails where `CI` is set. `Folders(t, engine)` is the fixture for areas that are folders.
