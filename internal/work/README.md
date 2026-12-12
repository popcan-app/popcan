# work

A work is one chat, run, task or MCP client together with what it holds: a lease per device (`slots.Manager`: a display, apps, device resources such as `keyboard` and `clipboard`) and server-level resources (`slots.Named`: `line:`, `alias:`, `account:`, `app:`). Every device call an agent, an MCP client or a skill makes passes `Use`, which needs the work in its context (`With`, `From`).

Guarantees:

- `Attached` keeps one value per work for other packages (the digest cursor), made on first use.
- No work, no device call: `Use` without a work in the context is `ErrNoLease`.
- `Acquire` takes a whole `Need` (device leases and server-level keys) at once. When what the work holds already covers it, nothing happens; otherwise the work gives up everything and queues for everything it held plus the new need. A work never adds to what it holds, so there is no wait-for cycle to look for and no grow. Inside one request the keys come first and devices follow in id order, so partial grants while the request is being filled cannot form a cycle either. Asking for another display of a device replaces the old one.
- Waits are bounded by the caller: after `wait` the answer is `*Queued` (what it waits for, its position, who holds it and for how long, retry after 15 s) and the place in the queue is kept; a request the wait already covers picks it up, a larger one replaces it.
- `Atomic(ctx, device, on)` starts or ends a section of the work's lease on device that a higher work's preemption waits for, at most the lease's `AtomicMax`; the owner's Stop still revokes at once.
- A paused lease (the owner took over or paused) waits in `Use`; a revoked, preempted or lost lease is released and the error returned; the next call asks again.
- `End` releases everything and drops the place in every queue; `Sweep` ends works idle for longer than their `Idle` (explicit MCP leases: 2 minutes; chats, tasks and runs have none and end with their turn or run), also while they wait, since every ask counts as use, and so does `Touch`, which the toolbox calls for every tool call made under a work.
- `With` puts a work in a context; `WithTurn` puts a chat turn's. `Renew(ctx)` returns the live work and counts the call as use; when a turn's work was ended by any path but the turn's own end (a safeguard: the owner's Stop revokes the lease and does not end the work, and chat and task works have no idle limit for a sweep), it begins a fresh one with the same kind, owner, label and idle limit, keeps what was attached (the digest cursor), swaps it into the context for the rest of the turn and records `renewed`. Another ended work stays `ErrEnded`. The turn's end ends whichever work is current. `Ended` is told for each device a work gives up, so decrypt windows bound to the work close (`network.LeaseEnded`).
- A work id is usable only by its owner (`Get` with the caller key); at most 1024 works live at once.
- Lease events (`queued`, `granted`, `requeued`, `lost`, `ended`, `renewed`) go to the `Record` callback, which writes them to the work's trace.
- `Holding(owner, device, display)` finds the owner's live work that holds a display of the device (the given one, or any), so a skill run an MCP client starts goes inside its own lease (`internal/toolbox`, DECISIONS 109).
- A run inside another's work `Borrow`s it: `Finish` (the chat turn's end) then ends the work only once the last borrowed run returns it, so a run outlives the turn that started it. The run takes its lease with `Extend`, which is `Acquire` except that a wait that times out or is cancelled is dropped and the work queues again for what it held before, so a run's failed wait never takes the owner's lease away.
- `HolderOf(device, pkg)` names the work that holds an app, which tags its traffic flows.

HTTP: `works-list` (`devices.read`) shows every live work with its leases, named resources and wait, and the named queue.
