# serverappstest

Fakes of what `internal/serverapps` stands on, in memory.

- `Runtimes`: a map from a machine to its runtime. A machine that is not in it is away.
- `Digests`: a digest made of the image's name; `Move` gives a tag another one, `Away` makes it unreachable. The zero value works.
- `Files`: every version of the files; trees are "1", "2" and so on. The zero value works.
