# exits/machine

An `exits.Pool` whose exits are other machines of the owner (kind `machine`, `Spec.Machine`). It opens connections with `machines.Lines.DialExit` and holds no tunnel of its own.

- `Health` follows `Lines.Exits`: `down` while the machine is away, or when it is no exit any more.
- A machine that is away or unknown is `exits.ErrDown`, never another way out. An address it refuses is an error of that connection alone.
- An exit that leaves the set, or becomes another machine, closes its connections.
- `Probe` measures the way to the machine and its resolver by opening `wire.Names`.

Tests run `exitstest.Run` over `machinetest`'s fake lines.
