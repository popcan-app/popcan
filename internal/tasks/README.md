# tasks

Scheduled and triggered tasks. A task is either a `script` task (one skill function, `slug#fn`, with fixed params) or an `agent` task (a prompt handed to the built-in agent through the `Agent` interface). It starts on one of: a five-field cron expression or an `every` period (both `internal/schedule`), one event from the closed list `Events` (`server-started`, `device-started`, `apk-installed`), or a hook (`internal/hooks`). A prompt may have none and is then started by hand.

## Hooks (DECISIONS 151)

- `Event` queues an event for every enabled task whose filter matches. `task_events` holds each event once for each task, for 30 days, so a repeat or a restart starts nothing twice. `readable` false (a setting of the owner) only marks the task `no-access`.
- `Pump` runs on every tick and soon after an event or the end of a run. It starts the oldest event of each task that is free, has not used up its rate and whose skill nobody edits. The event is marked as started, and its text deleted, before the run starts; only a full run queue puts it back.
- Caps: `MaxQueuedEvents`, `MaxHourScript`, `MaxHourPrompt`, `MaxDayScript`, `MaxDayPrompt`, `MinAgentGap` for an agent's, `MaxHourAll`. An event over `MaxQueuedEvents` leaves no row. `SetReadable` is asked again before an event leaves the queue, and `ErrBusy` from the agent keeps it there. A scheduled prompt that finds every place for a chat taken leaves no chat and tries again `BusyRetry` (a minute) later, never past its next regular time; a prompt started by hand gets 409. `MaxChain` runs, of this or another hook, that each bring the next event within ten seconds of their end set `restUntil` for `LoopRest`; turning the task on or saving it clears it.
- The function gets the event as `params.event`, the prompt as `Task.Fired`. The function must have the need `hooks.Need(kind)`, and so must the token that saved the task.
- `SyncHooks` makes one task for each hook in force (`source` `skill:<slug>`). They can only be turned on and off (`ErrOwned`) and have no Run now (`ErrByEvent`). While a setting a hook takes is empty, nothing starts it; a task it already has stays as the owner left it.
- `OnEvent` tells what came of an event: the kind and the task, never the text.

## Files (DECISIONS 151)

With `SetFiles`, a prompt is kept in `tasks/<slug>/TASK.md` (`source` `file:<slug>`, `source_key` the hash both sides agreed on). Saving, turning on or off and deleting write the file first; a file that changed meanwhile refuses the save (`ErrFile`). `SyncFiles` follows the files on main. Its `Author` says who changed them: the owner's change is taken as it is; one the owner accepted belongs to its agent or token, with their limits; anything else keeps a task off until the owner turns it on, and the file is corrected to say so. A file that cannot be read turns the task off (`bad-file`), a run its author may not have too (`not-allowed`). Prompts from before get files at the first sync.

## Guarantees

- The apps a task opens are closed when it is over, unless its `leaveOpen` is set (DECISIONS 640, 643). `RunNow` marks the run `ByHand`: somebody waits for it, so its app stays.
- Times are evaluated in the location passed to `New` and later to `SetLocation` (wiring passes the `server.timeZone` setting, the host's zone when unset); `SetLocation` recomputes the next time of every enabled scheduled task, then calls the `OnRescheduled` hook, which the app wires to `repair.Restore` so that tries brought forward after an outage (`RetryAt`) survive. Stored times are Unix seconds.
- `Tick` runs each due, enabled cron task once and moves `next_at` to the next time after now: missed runs during downtime are not replayed, and turning a task on never back-fills.
- A task with `every` (column `every`, DECISIONS 197) gets its phase from the server's seed (`schedule_seed`, made once by the migration) and the task id, so its times survive restarts and edits that keep the period. Due `every` tasks start on the tick they come due, all of them, since their phases already spread them out. Those late by more than a minute (a server back from downtime, a long hold) start in the order of `next_at`, at most `MaxEveryPerTick` (4) on one tick, and the rest stay due; `SetLocation` leaves an overdue `every` task's `next_at` alone, so runs missed while the server was down still collapse into one run after boot (DECISIONS 198). Cron tasks are read by a query of their own, so no backlog of `every` tasks holds them up, and start as before. `window service` follows the owner's service window (`SetWindow`, wired to `internal/upkeep`); a change of `upkeep.*` or `server.timeZone` recomputes every `next_at`. A prompt with `every` runs at most every 15 minutes (`ErrPromptTooOften`, for anybody), and anything an agent schedules keeps the same gap (`ErrTooOften`).
- While `SetHeld` says so (service time restarts the phone, `internal/upkeep`), `Tick` and `Pump` start nothing and leave due tasks and queued events as they are: each starts once when the hold ends. Run now, `Fire` and the owner's own runs are not held.
- A task never overlaps itself: if a run with its id is queued or running, the new run is recorded as `skipped`. A full run queue also records `skipped`.
- Script tasks run as a caller of kind `task`, never as the owner, so `skills.Authorize` lets them run only approved functions whose approval still matches the skill's tree hash; the owner editing a task never bypasses review. Agent tasks fail with `ErrUnavailable` until `SetAgent` is called.
- `Report` (wired to `runs.OnFinish`) updates the last status only for the task's latest run; a finish that arrives before the launch recorded its run id is held in a bounded map (256).
- `RetryAt` brings the next run of an enabled `cron` or `every` task forward to a given time, never back; a task without a schedule, switched off or gone answers false. After that run `next_at` is the regular one again. `internal/repair` uses it to try a task again after a transient failure, and `Seed` gives it the server's seed for the spread of those tries (DECISIONS 202).
- `Repairing` sets a task's last status to `awaiting-repair` while `internal/repair` repairs its failed run; launches are skipped without changing it until `Repaired` records the resumed run and its status.
- A task may carry the owner's own limits on the SMS and mail it sends (`sendLimits`, kept by `internal/sendlimits`, DECISIONS 148). Left out of an edit they stay. A token or agent that changes them gets `ErrLimits` (403), and the owner needs a recent sign-in to raise or drop one (`ErrRecent`, 428). They can come with `tasks-create` too: they are stored before the task and withdrawn when it cannot be stored, so a task never exists without the limits it was made with; for an API token or an agent the task is then not made at all.
- At most 500 tasks; names are one cleaned line of 120 runes, prompts 4000 runes, params 16 KiB of valid JSON.
- While somebody edits the task's skill (DECISIONS 142) a scheduled or event run is skipped with the last status `skipped-editing`: it does not fail, retry or start a repair. Run now still runs main.
- `Contribute` adds the next five enabled scheduled tasks to the shell's Scheduled activity.

## Who a task belongs to

`Create` and `Update` take the caller's principal and record it: an API token's id in `token_id`, nothing for the owner. Rows made before this column count as the owner's.

- A token may create, change, turn on or run a script task only when `skills.Authorize` would let it run the function itself: approved, with every need's scope (`ErrDenied` or the skills error, 403 or 409). An agent task needs `agent.chat` instead, because the built-in agent runs with its own scopes. Turning a task off and deleting it need only `tasks.write`.
- Saving a task makes it the saver's. A token that edits the owner's task binds it to that token; the owner saving a token's task (after seeing all of it) makes it the owner's. Turning a task on or running it does not change whose it is.
- A token's task never has more than that token's scopes at the time of each run, whatever started it (cron, event, `tasks-run`): the token is looked up (`Access.Tokens`) when the task is triggered and again for every need when the queued run starts. A revoked or expired token (`ErrNoToken`) or a lost scope starts no run and records `failed` without a run id; `OnRefused` gets the task and a fixed reason, which the app sends to the Inbox and to `task.failed` webhooks like a failed run. A token that runs another's task needs the scopes of both.
- Runs of a token's task, and runs a token starts, carry that token's id as the caller, so the per-token mail and SMS caps hold and that token sees the run. Other runs of tasks carry the task id and only the owner sees them.
- A `lite` token schedules script tasks only: an agent task would run on without the limits of its chats (DECISIONS 145).
- Without `Access` every token is refused; the owner's tasks do not need it.

## Tasks agents make

Agents schedule through their tools (`internal/toolbox`, DECISIONS 101): `AgentCreate` and `AgentUpdate` take a `Maker` (the agent's owner key, `agent:builtin`, its name and the chat's connection) and record them in `agent`, `agentLabel` and `agentConnection`; a prompt task runs on that connection while it exists, else on the default; `AgentGet` and `AgentUpdate` see only the maker's own tasks.

- A task made in a chat that something from outside had a say in (`Maker.Outside`) keeps that mark in `tasks.outside`, and so do the chats it starts. Trusted work that changes what the task runs clears it; a new name, time or switch does not (DECISIONS 316).
- At most `MaxAgentTasks` (20) per agent, and a cron schedule must leave `MinAgentGap` (15 minutes) between runs (`Cron.Gap`, worked out from the minute and hour fields; an hour stands for anything that runs at most hourly), or `ErrTooOften`. Events are allowed; a task never overlaps itself anyway.
- An agent's task never has more than the agent's scopes at the time of each run: `Access.Agent` answers them (nil while the built-in agent is off, which refuses every run, `ErrAgentDenied`), checked when the task is saved, when it is triggered and for every need when the queued run starts. Script tasks still run as caller kind `task`, so only approved functions on main run, never a draft.
- `RunTask` gets `owner` false when a token saved the task or started this run, true when the schedule or the owner started it. An agent's task is still not the owner's: the agent service gives it the owner's mark only on the external connection of the chat that saved it (only the owner's chats run there, DECISIONS 104); on any other connection an external agent refuses it. The owner saving it keeps it the agent's while the kind, function, parameters and prompt stay as the agent wrote them (renaming it, moving its time, turning it off); changing any of those makes it the owner's (clears `agent`), and the panel says so in the editor. A token saving it binds it to the token.

## API

`tasks.read`: `tasks-list`, `tasks-get`, `tasks-cron` (normalised expression and the next five times), `tasks-zone` (the zone schedules run in and its offset now, so the panel previews times in the server's zone, not the browser's). `tasks.write`: `tasks-create`, `tasks-update`, `tasks-enable`, `tasks-delete`. `tasks.run`: `tasks-run`. Runs of a task are listed with `runs-list?task=<id>`, which shows a token only its own runs. A task carries `tokenId` when a token made it and `agent`, `agentLabel` and `agentConnection` when an agent did.

`RunTask` gets `owner`: true only for a task the owner made that ran on its own trigger or by the owner's hand. An external agent (DECISIONS 92) refuses the others, except a prompt an agent saved in a chat on that external agent (DECISIONS 104).

Skills follow their app (DECISIONS 129): before a script task runs, `Skills.Ready` checks that its skill is not paused or held and that the phone has the apps the function needs. If not, the slot is skipped with the last status `paused` or `app-missing`, nothing is retried or repaired, and the task runs again at its next time. `OfSkill` and `DeleteSkill` back Delete integration.

## Waiting for a sign-in

A task whose last run waits for the owner is `waiting` and skips its slots, for 25 hours at most. `Continued` moves it to the run that goes on, and `CallerOf` says who that run is, with the rights left now (DECISIONS 138).
