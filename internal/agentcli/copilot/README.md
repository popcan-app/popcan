# copilot

The adapter of the GitHub Copilot CLI, unmodified and signed in by the owner.

## Guarantees

- The program is the npm package `@github/copilot-linux-<arch>` at a pinned version, downloaded on the owner's server when the owner adds the agent. The archive and the binary inside are checked against pinned SHA-256 sums; the archives were compared with the registry's SHA-512 when they were pinned. Its licence allows installing and running unmodified copies; Popcan's images do not contain it.
- `copilot login --device-code` prints GitHub's page and a code; the owner types the code there. Without a keychain the CLI keeps the sign-in only when its setting `storeTokenPlaintext` is on, and has no command for that setting, so `copilot-sign-in` (written next to the program at install) sets it and then starts the CLI's own command. The sign-in is in `~/.copilot/config.json` of the agent's volume.
- The CLI has no status command. The probe looks for a kept token by its name with `grep -q`, so nothing but the exit code comes out. Popcan deletes the file when GitHub refuses it (401), and keeps it when GitHub was only out of reach.
- The model is offered Popcan's tools and no others (`--available-tools`), and every other kind is denied as well. `COPILOT_ALLOW_PROCESS_SPAWN=0` keeps the CLI from starting any process.
- The program unpacks about 325 MB of code before it runs. That happens once, at install, beside the checked program (`COPILOT_PKG_CACHE_HOME`), where runs can only read.
- Before every run `start` deletes what could configure the CLI from its home: MCP servers, hooks, skills, agents, extensions, plugins and instructions. No run can write them; this holds if one ever could.
- It starts in the empty `/srv`, with custom instructions, GitHub's own MCP servers, updates, session sync and telemetry off. It has no workspace: `--add-dir` would also load skills, agents and hooks from there, so it edits with Popcan's tools, among them `workspace_shell`, whose container has the draft and no sign-in.
- `@path`, `!command` and `/command` in a message are text. The CLI adds the size of a file named with `@`, never what is in it.
- Its container reaches `github.com`, `api.github.com` and `*.githubcopilot.com` only; GitHub's telemetry and experiment hosts are refused.

## Limits

- GitHub gives the CLI's sign-in the scopes `repo`, `gist`, `codespace` and `read:org`. The token is out of reach for the model and for skills, but whoever controls the server has it.
- While it runs, the CLI tells only the tokens the model wrote. What the model read comes at the end, from the CLI's own session log, so a budget can stop a run late. A run that was cut off leaves no sum: what it read counts with the next message of that chat.
- It does not say when a used-up plan resets.
- GitHub Enterprise with data residency (`ghe.com`) is not supported.
- Not checked, because it needs an account: a real answer over `githubcopilot.com` and the words of every plan's limit.

`testdata/` is output of the real CLI (1.0.128) through `start` against a scripted model, without its lists of skills and notices. `refused` is GitHub's own answer to a made-up token, and `offline` the same without a network. To move to a new version change the version and all four checksums, record the files again and run `TestITWorkspaceIsData` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
