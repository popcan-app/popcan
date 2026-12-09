# runs

A run is one call of a skill function by the owner, an API token, an MCP client, the built-in agent or a schedule: its ref (`slug#fn`), who asked (a display label and a caller kind), the task, device and display it is for, its status (`queued`, `running`, `done`, `failed`, `cancelled`), the steps and log lines the script reported, and its result or error.

- `Submit` queues a run and returns it at once; a fixed pool of workers (default 4) runs the queue (default 64; a full queue is `ErrQueueFull`). `Wait` waits up to a limit for a run to finish; `Cancel` stops a queued or running run through its context.
- Steps (≤ 200, ≤ 200 runes each), log lines (≤ 200, control characters removed) and results (≤ 64 KiB, larger results are replaced by `{"truncated":true}`) are script output: untrusted display text.
- Every state change is stored in the `runs` table; history keeps the newest 2000 runs. Runs left queued or running by a restart are marked failed at `Start`.
- The skill call receives the run's id, device and display (`skills.Hooks`), so artifacts record which run saved them and `artifacts.screenshot` knows the device.
- A panic in a call is recovered and fails only that run (SEC-10). `OnFinish` callbacks run after each run ends (usage counters).
- `Contribute` adds running runs to the shell's live activity and queued runs, with their position, to "up next".
- HTTP: `runs-list`, `runs-get` (`skills.read`), `runs-start` (authorizes the caller against the skill review first) and `runs-cancel` (`skills.run`).
