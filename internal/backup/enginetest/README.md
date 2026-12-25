# enginetest

The conformance suite of [internal/backup/engine](../engine/README.md) and its fake in memory.

`Run(t, factory)` checks an engine. A `Fixture` names areas that are not made yet and knows how to lose a file of data and a key file of one. A case is a function in `suite.go` with a line in `Run`; it holds for every engine, so what only the fake or only the real program can do is tested beside that.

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
