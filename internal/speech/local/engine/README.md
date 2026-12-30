# engine

The client of the program that understands and speaks on this server. It starts the program through `local.Containers`, talks to it over two unix sockets and is what `ai` asks when a role has no model.

- `engine.go` starts, stops and changes the program, `hear.go` and `speak.go` are its two sockets, `trial.go` tries a new version before it is used, `local.go` answers for the roles `stt` and `tts`.
- Everything the program says is treated as hostile: the length of a line, a message and a piece of sound is limited, and an answer that breaks the protocol ends the turn.
- An error names what went wrong and never the text or the sound.
- A trial runs beside the version in use and leaves nothing behind when it fails.

`enginetest` has containers with a program made up in memory. `FuzzAnswers` covers the answers; `TestTheRealProgram` (tag `it`) runs the published program.
