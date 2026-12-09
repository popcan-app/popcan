# exits/mux

An `exits.Pool` that hands each spec to the pool of its kind, so the server runs one pool per exit kind behind the one
contract. The composition root passes the pools by kind (`New(map[kind]exits.Pool)`); this package imports none of
them.

- `Apply` runs `exits.Check` over the whole set (ids are unique across kinds), refuses a kind without a pool
  (`ErrSpec`), and asks every pool that implements `Validator` to accept its part before any pool applies anything,
  so a refused set changes nothing. Then each pool gets its part, an empty part for a kind with no specs, in kind
  order. A pool whose `Apply` still fails keeps the exits it had; the error is returned.
- `Validate` runs the same checks as `Apply` without applying anything (used by `network` to refuse an exit before it
  is saved and to leave a refused row out of the set, so one bad row never blocks every exit).
- `Dial` and `Probe` go to the pool that holds the exit (`ErrUnknown` otherwise, `ErrClosed` after `Close`).
- `Health` merges every pool's health in id order. `Close` closes every pool.

Tests run `exitstest.Run` over two fakes with specs of both kinds, plus routing, refusals and a failing pool.
