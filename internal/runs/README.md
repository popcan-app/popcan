# runs

A run is one call of a skill function by the owner, an API token, an MCP client, the built-in agent, a Wallet item, a widget or a schedule: its ref (`slug#fn`), who asked (a display label and a caller kind), the task, profile and display it is for, its status (`queued`, `running`, `done`, `failed`, `cancelled`, `queued-timeout`), the work whose lease and trace it used, the steps and log lines the script reported, and its result or error.

- `Submit` queues a run and returns it at once; a fixed pool of workers (default 4) runs the queue (default 64 waiting besides the running ones; more is `ErrQueueFull`). With `Config.Leases` a run first holds its lease (the skill's app and the function's `apps:` needs on its display, `internal/app`) and only then reaches a worker, so time in the queue never counts against the script's timeout and never takes a worker; a lease not granted within 2 minutes ends the run as `queued-timeout`, which is not a script failure; its error (`QueueTimeout`) names the work holding the display, how long it has held it, and that the holder's own caller should run inside it (`Request.Work`) or release it. The lease is released when the run ends. `Wait` waits up to a limit for a run to finish on the live run's end channel (no polling) and answers its snapshot, steps and logs so far, when the limit comes first (the toolbox's `runs_wait`, DECISIONS 119); `Cancel` stops a queued or running run through its context.
- Steps (≤ 200, ≤ 200 runes each), log lines (≤ 200, control characters removed) and results (≤ 64 KiB, larger results are replaced by `{"truncated":true}`) are script output: untrusted display text.
- Every state change is stored in the `runs` table; history keeps the newest 2000 runs. The parameters are stored too (at most 64 KiB, never returned by the API) so `runs_resume` can run a failed function again; `ListCaller` lists one caller's runs. Runs left queued or running by a restart are marked failed at `Start`.
- The skill call receives the run's id, profile and display (`skills.Hooks`), so artifacts record which run saved them and `artifacts.screenshot` knows the display.
- A panic in a call is recovered and fails only that run (SEC-10). `OnFinish` callbacks run after each run ends (usage counters).
- `Contribute` adds running runs to the shell's live activity and queued runs, with their position, to "up next".
- The owner sees every run; a token sees, lists and cancels only runs whose caller id is its own (`GetAs`, `ListAs`, `CancelAs`; anything else is 404 or missing from the list). That covers its calls over HTTP and MCP and its own tasks; another caller's result, log, steps and error never reach it. Runs stored before the caller id was recorded are the owner's. In the shell's live activity, other callers' runs show without their steps.
- `runs-start` by the owner runs as the owner. With `source: "widget"` (what the panel sends when the function was named by a widget, which agents write) it runs as caller `widget`: only an approved function, under the agent mail and SMS policies, and never one that pays (409): that goes through `widgets-tap` and the Inbox, which sets `Request.Confirmed` (DECISIONS 141). For a token `source` changes nothing.
- A failed run keeps its `failure` (which checkpoint or check, where, expected and observed; ≤ 16 KiB) from `skills.Hooks.Failed`, and a resumed run its `resumeOf`. `Request.Resume` replays recorded steps, `Request.Draft` runs the caller's draft and `Request.DryRun` stops before a risky function's first mutating call and keeps Wallet and widget writes unsaved (`skills.Hooks`), and `Request.Work` runs inside an existing work (the lease holder reuses it). `TakeLease`, called from an `OnFinish` callback, hands the finishing run's lease to the caller instead of releasing it (`internal/repair`). `Health` returns the last finished run of each ref.
- HTTP: `runs-list`, `runs-get` (`skills.read`), `runs-start` (authorizes the caller against the skill review first) and `runs-cancel` (`skills.run`).

## Waiting for a sign-in

A run whose skill needs the owner to sign in ends as `waiting` without the phone (DECISIONS 138). `Settle` moves it once: to `continued` with `continuedAs`, the run that goes on, or to `failed`. Finish hooks do not run for `continued`, and `Health` ignores both. `Cancel` works on a waiting run. `Resuming` builds the request that goes on with a run; `runs_resume` uses it too, and it refuses when a step that paid, sent or deleted could run again. `Config.Hide` is applied to steps, logs, results and errors before they are kept.

## Declared displays and networks

`Config.Leases` may be a `Placer`: the run then records the display it was placed on. When a skill declared `wait` for its exit and none is up, the skill call itself waits up to two minutes before its code starts (DECISIONS 150); the run holds its lease and its worker meanwhile.

## Hooks

A run that a hook started carries the kind of its event (`event`), also when it is resumed. The id of the event goes to the skills service for the rules of codes (`skills.Hooks.Event`); it comes from the parameters only when the request names an event.
