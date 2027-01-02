# work

A work is one chat, run, task or MCP client together with what it holds: a lease on the phone (`slots.Manager`: a display, app targets `"com.pkg"` or `"com.pkg@<user>"`, and device resources such as `keyboard` and `clipboard`) and server-level resources (`slots.Named`: `line:`, `alias:`, `account:`, `app:`). Every phone call an agent, an MCP client or a skill makes passes `Use`, which needs the work in its context (`With`, `From`).

Guarantees:

- `Attached` keeps one value per work for other packages (the digest cursor), made on first use.
- No work, no phone call: `Use` without a work in the context is `ErrNoLease`.
- `Acquire` takes a whole `Need` (display/apps/resources and server-level keys) at once. When what the work holds already covers it, nothing happens; otherwise the work gives up everything and queues for everything it held plus the new need. A work never adds to what it holds, so there is no wait-for cycle to look for and no grow. Inside one request the keys come first and the phone lease follows, so partial grants while the request is being filled cannot form a cycle either. Asking for another display replaces the old one.
- Waits are bounded by the caller: a lease nobody holds is granted however short `wait` is, a busy server included, and also when its display or copy of an app has to be made first (up to 10 s, then the answer names the phone as what it waits for); otherwise after `wait` the answer is `*Queued` (what it waits for, its position, who holds it and for how long, retry after 15 s) and the place in the queue is kept; a request the wait already covers picks it up, a larger one replaces it.
- `Atomic(ctx, on)` starts or ends a section of the work's lease that a higher work's preemption waits for, at most the lease's `AtomicMax`; the owner's Stop still revokes at once.
- A paused lease (the owner took over or paused) waits in `Use`; a revoked, preempted or lost lease is released and the error returned; the next call asks again.
- `End` releases everything and drops the place in every queue; `Sweep` ends works idle for longer than their `Idle` (explicit MCP leases: 2 minutes; chats, tasks and runs have none and end with their turn or run), also while they wait, since every ask counts as use, and so does `Touch`, which the toolbox calls for every tool call made under a work.
- `With` puts a work in a context; `WithTurn` puts a chat turn's. `Renew(ctx)` returns the live work and counts the call as use; when a turn's work was ended by any path but the turn's own end, it begins a fresh one with the same kind, owner, label and idle limit, keeps what was attached (the digest cursor), swaps it into the context for the rest of the turn and records `renewed`. Another ended work stays `ErrEnded`. The turn's end ends whichever work is current. `Ended` is told when a work gives up its phone lease, so decrypt windows bound to the work close (`network.LeaseEnded`). `Over` is told when a work itself ends, held or not, so what was kept for it alone goes (`browsersessions.End`).
- A work id is usable only by its owner (`Get` with the caller key); at most 1024 works live at once.
- Lease events (`queued`, `granted`, `requeued`, `lost`, `ended`, `renewed`) go to the `Record` callback, which writes them to the work's trace.
- `Holding(owner, display)` finds the owner's live work that holds a display (the given one, or any), so a skill run an MCP client starts goes inside its own lease (`internal/toolbox`, DECISIONS 109).
- A run inside another's work `Borrow`s it: `Finish` (the end of the chat turn, or of the run that began the work) then ends the work only once the last borrowed run returns it, so a run outlives the turn that started it. The run takes its lease with `Extend`, which is `Acquire` except that a wait that times out or is cancelled is dropped and the work queues again for what it held before, so a run's failed wait never takes the owner's lease away.
- `HolderOf(pkg)` names the work that holds an app target, which tags its traffic flows.

HTTP: `works-list` (`devices.read`) shows every live work with its leases, named resources and wait, and the named queue.

`Need.Shape` asks for a display of a declared size (DECISIONS 150); a lease on a display of another shape does not cover it.

`Queued` says why (`reason`), how long the owner keeps the main screen at most (`freeInMs`) and what works now (`next`). `ForChat` ties a work to a chat and to the time the owner wrote there, `OwnerWait` says that a chat waits for the owner, `Give` hands it the main screen, and `Waits` hears when a wait begins or ends (DECISIONS 452).

`SetChain` ties a work to the automation it belongs to (`internal/opened`) and to the chat that does it; `Renew` keeps it. `Granted` hears that such a work got the phone, before whoever asked for it does, `Ending` that it is over while it still holds its lease, and `InChain` says whether another live work belongs to the same automation (DECISIONS 640).

`Pause` lets a lease go while a work waits for something outside the phone, and answers how to take the same lease back (DECISIONS 151). A work that others run in, that queues or that holds nothing keeps what it has.
