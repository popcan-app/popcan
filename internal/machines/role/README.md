# role

What a machine with a server of Popcan is, in one file beside its term: `role.json`. Without the file the server is the main one, as every server is that never moved.

| State      | What the machine does                                                         | Becomes                                                              |
| ---------- | ----------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| none       | The main one: the only state that gives orders                                | `frozen`, `replaced`, `waits` (its old data is gone)                 |
| `waits`    | Helps, in the container of a server, so that it can become the main one       | `begun`                                                              |
| `frozen`   | Stands still for the last copy. It goes on by itself when nothing comes of it | none, `given`                                                        |
| `given`    | Gave the role away. **Writing this is the switch**                            | `helps`; none, only after the other one answered `main.drop`         |
| `begun`    | Has the role and puts the data in its place                                   | none; `waits` when the data does not open, and then it gave no order |
| `helps`    | Was the main one, helps the new one, keeps its old data                       | `waits`; none by the owner's word alone                              |
| `replaced` | Heard with a proof that another server took over after a loss                 | none by the owner's word alone                                       |

- `Read` of a file that says nothing clear is `ErrBroken`, and so is one that says what no file may say. Whoever gets it does not begin.
- `Change` checks the step against the table and is on the disk when it returns, whole or not at all.
- A machine that dropped a job, or failed at it, keeps `waits` with a code and never begins that job (`MayBegin`). Its answer to `main.drop` is on its disk first, so the old server may go on after it. To read `waits` in the facts is not enough: an order to begin may still be on its way.
- `waits` is never removed, because a server without the file is the main one. `popcan helper` works with it.
- No clock decides who the main machine is. The disk of the old one does, once.
