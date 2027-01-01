# agentcli

The contract of external agents: published agent CLIs that bring their own loop and their own sign-in, and run on this server for the owner (DECISIONS 92 and 93). `Adapter` carries only what differs between CLIs; everything else is shared:

- `agentcli/<id>`: one adapter. `claude` (Claude Code), `antigravity` (`agy`), `codex` (OpenAI Codex) and `copilot` (GitHub Copilot CLI).
- `agentcli/npm`: the install script of a CLI that comes as one npm package per architecture.
- `agentcli/host`: install, sign-in state, one run, limits, cancel and clean-up.
- `agentcli/gateway`: the only address an agent can reach: Popcan's tools with a token per run, and a guarded way out to the internet.
- `internal/devices/docker` (`Agents`): the `Runtime` that makes hardened containers.
- `internal/agent` (`external.go`): chats, tasks, approvals, budget and history, through the same code as the built-in loop.
- `agentcli/fake` and `agentcli/agentclitest`: a fake agent and the suite every adapter passes.

## Guarantees

- The contract has no place for a credential: an adapter names the CLI's own sign-in command, the hosts of its vendor's sign-in pages and a probe of which only the exit code is read.
- An adapter names the hosts its CLI needs (`Network`), for the install and for everything after it. The gateway refuses the rest. Only a CLI whose vendor names no hosts leaves the list empty, which means any public host.
- A turn's prompt, system prompt and token travel in files, never in arguments or the environment.
- `Turn.Quick` is a short request of Popcan itself. Claude Code and Codex then run without the MCP server, with Popcan's text as the only system prompt, low effort and no conversation kept on disk. Codex 0.178.0 still lists its code tool in the request; without its host every call of it fails. Copilot and Antigravity have no such flags known, so they run as always, against an endpoint without tools. A quick run neither sets nor clears the limit the host shows for the agent.
- A CLI without `Capabilities.Files` never gets the workspace: its file tools cannot be held inside one folder. It edits with Popcan's `workspace_` and `skills_` tools.
- Files of a workspace are data: a CLI gets them in `WorkspaceDir` (`Turn.Workspace`), never starts there and takes no settings, hooks, plugins, MCP servers or instructions from them by itself.
- Commands run beside the CLI, never in its container: `RoleShell` has no sign-in, no token, no volume of another container and only the package registry on its way out.
- `Info.Answer` is how many bytes of one answer the CLI passes on to its model, measured with the published CLI; zero is more than Popcan gives. `TestITAnswersArrive` (`internal/app`, tag `it`, a scripted model, no account) proves it, and with `POPCAN_IT_MEASURE=1` finds it: run it for every new version.
- `Failed`, `Limited` and `SignedOut` carry no text, so a vendor's error cannot reach a log, a chat or an API answer.

## How to add an agent

1. Make `internal/agentcli/<id>` with a type that implements `Adapter`:
   - `Info`: id (part of container and volume names), name, vendor, the vendor's terms, model suggestions, the hosts it needs, and which of resume, model, system prompt and confined file tools the CLI supports. The host folds a system prompt into the message when the CLI has none.
   - `Recipe`: a base image pinned by digest, a non-root user, the install script that fetches the CLI the way its vendor publishes it, a pinned version and the SHA-256 of the program per architecture. The install runs once into an empty volume, through the proxy.
   - `SignIn`: the vendor's own sign-in command, which prints a page and exits with 0 without a terminal; the hosts that page may be on; and a status command whose exit code says whether someone is signed in. Either the page shows a code that the command takes from standard input, or the command prints a code for the page: then `Code` finds it. `Drop` deletes a sign-in the vendor refused, when the status command only looks whether there is one.
   - `Turn`: argv, environment and files of one run. Turn off the CLI's own tools, file access and updates; with `Turn.Workspace` and `Capabilities.Files` allow reading, searching and editing below `WorkspaceDir`, reading below `PackagesDir` and nothing else, no shell above all, since the container holds the sign-in (the host gives every CLI `workspace_shell` in a container of its own); give it `Turn.MCP` as its only MCP server with `CallTimeout`; when the CLI loads tools by need but does not name them to its model, add `Turn.Tools` to the system prompt; pass `Turn.Session` to resume.
   - `Decoder`: one line of output to events. Report usage per model call while it streams, or the budget can only stop a run at its end. `Usage.Input` is without what came from the cache or was written to it: some CLIs count both in, some do not, and only a real account shows which. Name the file of the CLI's own file tools (`ToolUse.File`, `Writes`).
2. Read the vendor's terms first: some plans may not be used by other programs, or only by a person at a keyboard, while tasks and repairs run by themselves (DECISIONS 152). Only an unmodified CLI the owner signed in to belongs here.
3. Record real output (done, limit, signed out, error, lost session) into `testdata/` and run `agentclitest.Run` on it; add a fuzz target for the decoder and the CLI to `TestITWorkspaceIsData`. Run the `it` tests on an engine of their own: the server and the tests of `internal/app` remove every run and install container they find on theirs.
4. Add one line to `externalRegistry` in `internal/app/external.go`, and the package to the untrusted parsers in `AGENTS.md`.

Nothing else changes: the panel lists what the registry holds.
