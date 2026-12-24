# runner

`scripthost.Engine` over the runner of `popcan-app/agents`: one Bun process per session, started by a supervisor the server reaches over a byte stream. `New(Starter)` is the engine, `NewPool(Link, Options)` the `Starter` that shares one supervisor among all sessions, and a `Link` dials a supervisor: `docker.Runners` runs it in a container (`popcan server`), `Local{Command}` as a child process (tests).

Skills are written by agents, so a runner is **never trusted**: it may be taken over by the script inside it. The server answers every frame by its own records of the session.

## Guarantees

- Capabilities, `Mutates`, describe's ban on host calls, `MaxHostCalls`, `MaxValueBytes`, `MaxLogLines` and every text and list cap are enforced here, whatever the runner says. Lists in an answer have at most 10,000 items, and the answer of everything but `Call` and `Test` is at most `MaxValueBytes` and 64 KiB. Host functions, grants and what they reach stay in the server.
- A host function's error keeps its identity (`errors.Is`) when the script lets it through. Any other error is rebuilt from the kinds on the wire; a runner cannot claim `ErrUnavailable`.
- Time: `Limits.Timeout` counts from the moment a session has its process, so waiting for a supervisor does not use it up. At the limit, or when the caller's context ends, the process is killed, what it sent ahead is dropped and the result is `ErrTimeout`.
- `ErrUnavailable` says nothing about the script and the call may be repeated later: no supervisor yet, the link was lost, 32 sessions run already, a process could not start, or the image does not work. A session cut off in the middle says that what it did stays done. A process that ran out of memory is `ErrTooLarge`, one that ended before its answer `ErrScript`, one that sent rubbish or a panic in a host function `ErrPanic`.
- At most `MaxChecks` (4) describes, lints and tests run at once. `Call` has no cap of its own (`runs` has).
- Successful answers about files alone (describe, lint, checks, analyze) are kept in memory, at most 16 MiB, under the SHA-256 of the whole request, so unchanged files are checked once. Calls, tests and failures are never kept.
- `Lint` checks all files in one session of at most `MaxLintFile` (5 s). When a file ends it, every file gets its own session: one that is too deep, too slow or too large is one error at its line 1 and the files after it are still checked, until `MaxLint` (15 s); then the last problem says the rest was not checked.

## The pool

- One supervisor at a time, dialled when a session needs it and let go after `Options.Idle` (2 min) without sessions.
- A start belongs to the pool, not to the session that asked: an image download goes on (30 min at most) while sessions wait `Options.Wait` (10 s) and then get `ErrUnavailable` with "still starting". A failed start is tried again by the next session.
- Every new supervisor first runs an empty session. An image of another protocol version, or one that does not work, is found here with an error that names the setting, before any script is blamed.
- A lost link ends its sessions with `ErrUnavailable`; the next session dials again.
- A supervisor that does not confirm the end of a session, or takes no input, for 10 s is taken for stuck and replaced. A session both sides end at the same moment needs no confirmation. Scripts run as the same user as their supervisor, so one could stop it.
- A session that sends more than 34 MiB the server has not asked for is ended alone.

## Wire format

Supervisor stream, both ways: session id (uint32, big-endian), type (0 open, 1 data, 2 close, 3 open a bundle session), length (uint32), payload of at most 1 MiB. Open carries the time zone; close from the supervisor carries the reason (`done`, `crash`, `memory`, `busy`, `failed`). Inside a session, protocol `Version` (2; the request also carries `slug` from `Env.Slug` and `layout` from `Env.Layout`, or `module` for `Lint`, `Checks` and `Analyze` of files with an `index.tsx` and no `index.ts`): frames of a uint32 length and a JSON document of at most `MaxFrame` (32 MiB). The server sends one request; the runner sends `log`, `step` and `stepEnd` (no answer), `host`, `now`, `rand`, `checkpoint` and `stepBegin` (one answer each) and ends with `done`.

## Packages (DECISIONS 216)

`Host.Bundle` opens a session of type 3 (`StartBundle`): the supervisor starts itself inside the same walls as a runner and runs `Bun.build` over the files of vetted packages it is sent (`node_modules/<name>/...`, base64), with no network and no install, macro or addon; nothing of the packages runs. It answers one ES module of at most `MaxBundleCode` (4 MiB) that exports each requested name, or a refusal (`ErrBundle`, also `ErrInvalid`) when a package imports a closed built-in (`fs`, `child_process`, `net` and the like, `bun:*`) or a native file. A lost or slow session (`MaxBundle`, 2 minutes) is `ErrUnavailable`. `Env.Packages` sends the imports and the code in the request (`npm`); the runner lets the module import those names only, and loads the code lazily, after its lockdown. The supervisor's side is in `popcan-app/agents` (its DECISIONS 14).

## Pages (DECISIONS 278)

`Host.BuildPage` sends one React file with server functions and React's files to the same kind of session. The bundler cuts the file in two without running it and answers a `Page`: `Browser`, the finished script that every visitor may read, and `Server`, source that runs here as `index.ts` and is never sent to a visitor. A page that cannot be split safely is `ErrPage` with the line and column. What comes back is checked by `pageOf`: names are identifiers, sizes have limits, neither half is empty. Nothing calls it outside tests yet.

## The bundle

`bundle/` holds `runner.js`, `supervisor.js` and `bundler.js` built from a commit of `popcan-app/agents` (`make agents`; `AGENTS_VERSION` names the commit and the hash `make check` verifies; `THIRD-PARTY.txt` has the licences of the packages inside). It is for tests and development only: nothing embeds it in the binary, and production uses the image.

`Local` starts the supervisor with an empty environment and no containment at all. Never point it at agent-written source on a server.
