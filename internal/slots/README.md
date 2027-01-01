# slots

Displays, leases and the queue of the single phone (`Core` is the pure allocation state with no clock and no I/O; every call takes `now`; `Manager` serializes it, blocks `Acquire` until a grant, creates displays through `DisplayOps` and removes idle ones in `Sweep`). `Enqueue` submits without blocking and returns a `Ticket` to `Wait` on or `Cancel`. `Named` queues server-level resources (`line:`, `alias:`, `account:`, `app:` keys). `internal/work` builds works on top of both.

Guarantees (property-tested over random sequences):

- A package target (`"com.pkg"` or `"com.pkg@<user>"` validated with `deviceapi.ParseAppTarget`) is held by at most one lease unless `MaxClones > 0` for a bare `"com.pkg"` target, which grants up to `1 + MaxClones` concurrent leases per package on separate displays (`Users` maps packages in clone slots or explicit `@<user>` targets to Android profile user ids through `ProfileOps`); an exclusive resource (everything but `audio`) by at most one; a display by at most one.
- An app of a lease that ended on a virtual display is frozen, unless another lease holds it or that display, or the main screen shows it. A lease on the app or its display thaws it, and so does the owner: `Touched` looks at the app in front three times within 3.3 seconds after a touch, about once a second while touches go on. An app the phone no longer has is forgotten (`Keep`, `ErrGone`). Freezes and thaws run one at a time, each after a look at the leases there are by then (DECISIONS 338).
- What automations left open (`Opened`, `internal/opened`) is closed when a lease ends, on every display, and by `Tidy` (DECISIONS 640). Both hold the lock of freezes, and `Wait` needs it too, so nobody gets a lease on an app while it closes. An app stays while a lease holds it or a waiter asks for it; the phone is told which displays somebody looks at and keeps what is in front there, in a call, playing or at work. What it keeps is thawed, not frozen and asked about again; a phone that cannot close (`ErrCannot`) freezes as before. One app takes at most 5 s, one pass 10 s. `Leave` keeps the apps of an automation open and running, and `Sweep` keeps a display with such an app.
- Virtual displays never exceed the device budget (`Profile.MaxDisplays`: memory, CPU and watched streams, capped at `ImageMax`, 8 by default or 16 in `HeadlessProfile`).
- `any` and `new` never take display 0; `main` and `display:0` wait while the owner is present (input in the last 120 s, or pinned by Take over). A request with `Asked` after the last touch does not wait for touches, only for the pin; `Give` hands display 0 to one holder and ends the pin. `Why` says what a waiter waits for right now, until when, and whether a display of its own is free.
- Conflicts are checked in the order package → resource → display budget, and every waiter has a reason the panel shows.
- Priorities: owner 100, MCP 50, built-in agent 45, script run 40, task 20, schedule 10; ties first come first served; aging +1 per 30 s, capped below the next class.
- Preemption is cooperative: a higher conflicting request marks the holder; its next `Check` returns `ErrPreempted` unless it is inside `Atomic` (or between `EnterAtomic` and `LeaveAtomic`) for less than its `AtomicMax` (default 20 s, max 60 s). The owner's Stop revokes at once (`ErrRevoked`); lost displays give `ErrDisplayLost`.
- Idle virtual displays are removed after 2 minutes without a holder. The queue holds at most 256 waiters.
- Equal input gives equal decisions (leases ordered by id, displays by number).
- A lease holds at most 16 apps.
- A paused lease answers `Check` with `ErrPaused`; `Handle.Active` waits until the owner resumes.
- `Blockers` names the holders a waiter waits for (apps, exclusive resources, an explicitly named display; a full display budget blocks on nobody), for the queued answer in `internal/work`.
- `Named`: all keys of a request at once, the same classes and aging, ties first come first served, at most 16 keys per request and 256 waiters.

A request may carry a `Shape` (width, height, dpi). It gets a virtual display of exactly that shape, and displays of different shapes are never shared (DECISIONS 150).
