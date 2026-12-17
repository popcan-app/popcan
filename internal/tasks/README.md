# tasks

Scheduled and triggered tasks. A task is either a `script` task (one skill function, `slug#fn`, with fixed params) or an `agent` task (a prompt handed to the built-in agent through the `Agent` interface). Each task has exactly one trigger: a five-field cron expression or one event from the closed list `Events` (`server-started`, `device-started`, `apk-installed`).

## Cron

`ParseCron` is a small parser written here (minute hour day-of-month month day-of-week): `*`, lists, ranges, steps, month and weekday names, `7` as Sunday, and the macros `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`. When both day fields are restricted a day matches either one (the classic rule). Expressions longer than 120 bytes and expressions that can never fire (`0 0 30 2 *`) are rejected. `Next` looks at most five years ahead and is bounded in iterations. `String` returns a normalised form that parses to the same schedule. `FuzzParseCron` checks that the normalised form is stable and that `Next` always moves forward to a whole minute.

## Guarantees

- Times are evaluated in the location passed to `New` and later to `SetLocation` (wiring passes the `server.timeZone` setting, the host's zone when unset); `SetLocation` recomputes the next time of every enabled scheduled task. Stored times are Unix seconds.
- `Tick` runs each due, enabled cron task once and moves `next_at` to the next time after now: missed runs during downtime are not replayed, and turning a task on never back-fills.
- A task never overlaps itself: if a run with its id is queued or running, the new run is recorded as `skipped`. A full run queue also records `skipped`.
- Script tasks run as a caller of kind `task`, never as the owner, so `skills.Authorize` lets them run only approved functions whose approval still matches the skill's tree hash; the owner editing a task never bypasses review. Agent tasks fail with `ErrUnavailable` until `SetAgent` is called.
- `Report` (wired to `runs.OnFinish`) updates the last status only for the task's latest run; a finish that arrives before the launch recorded its run id is held in a bounded map (256).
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

Agents schedule through their tools (`internal/toolbox`, DECISIONS 101): `AgentCreate` and `AgentUpdate` take a `Maker` (the agent's owner key, `agent:builtin`, its name and the chat's connection) and record them in `agent`, `agentLabel` and `agentConnection` (migration 00265); a prompt task runs on that connection while it exists, else on the default; `AgentGet` and `AgentUpdate` see only the maker's own tasks.

- At most `MaxAgentTasks` (20) per agent, and a cron schedule must leave `MinAgentGap` (15 minutes) between runs (`Cron.Gap`, worked out from the minute and hour fields; an hour stands for anything that runs at most hourly), or `ErrTooOften`. Events are allowed; a task never overlaps itself anyway.
- An agent's task never has more than the agent's scopes at the time of each run: `Access.Agent` answers them (nil while the built-in agent is off, which refuses every run, `ErrAgentDenied`), checked when the task is saved, when it is triggered and for every need when the queued run starts. Script tasks still run as caller kind `task`, so only approved functions on main run, never a draft.
- `RunTask` gets `owner` false when a token saved the task or started this run, true when the schedule or the owner started it. An agent's task is still not the owner's: the agent service gives it the owner's mark only on the external connection of the chat that saved it (only the owner's chats run there, DECISIONS 104); on any other connection an external agent refuses it. The owner saving it keeps it the agent's while the kind, function, parameters and prompt stay as the agent wrote them (renaming it, moving its time, turning it off); changing any of those makes it the owner's (clears `agent`), and the panel says so in the editor. A token saving it binds it to the token.

## API

`tasks.read`: `tasks-list`, `tasks-get`, `tasks-cron` (normalised expression and the next five times), `tasks-zone` (the zone schedules run in and its offset now, so the panel previews times in the server's zone, not the browser's). `tasks.write`: `tasks-create`, `tasks-update`, `tasks-enable`, `tasks-delete`. `tasks.run`: `tasks-run`. Runs of a task are listed with `runs-list?task=<id>`, which shows a token only its own runs. A task carries `tokenId` when a token made it and `agent`, `agentLabel` and `agentConnection` when an agent did.

`RunTask` gets `owner`: true only for a task the owner made that ran on its own trigger or by the owner's hand. An external agent (DECISIONS 92) refuses the others, except a prompt an agent saved in a chat on that external agent (DECISIONS 104).

Skills follow their app (DECISIONS 129): before a script task runs, `Skills.Ready` checks that its skill is not paused or held and that the phone has the apps the function needs. If not, the slot is skipped with the last status `paused` or `app-missing`, nothing is retried or repaired, and the task runs again at its next time. `OfSkill` and `DeleteSkill` back Delete integration.

## Waiting for a sign-in

A task whose last run waits for the owner is `waiting` and skips its slots, for 25 hours at most. `Continued` moves it to the run that goes on, and `CallerOf` says who that run is, with the rights left now (DECISIONS 138).
