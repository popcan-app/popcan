# antigravity

The adapter of the Antigravity CLI (`agy`), Google's own CLI, unmodified and signed in by the owner.

## Guarantees

- The program is the published release archive at a pinned version, downloaded on the owner's server when the owner adds the agent; the binary inside is checked against a pinned SHA-256. Popcan's images do not contain it.
- The owner signs in on Google's page; `agy login --no-browser` prints it and takes the code. Popcan runs `agy login --status` and reads only its exit code.
- Popcan's tools are the only MCP server of a run. The CLI cannot drop its built-in tools, so rules deny commands, workflow scripts, writes, web pages and the container's files, the run's own files among them; the CLI itself protects its sign-in.
- Before every `read_file`, `write_file`, `edit_file` and `run_workflow`, by a subagent too, the CLI asks `guard.js` (a `PreToolUse` hook) and refuses each path that is not below a folder the rules open, whether it exists or not, and every workflow. `guard.js` and `hooks.json` come from the run's read-only input, and the model cannot write the copy of `hooks.json` the CLI loads. Behind it are the rules: before each run `start` lists what lies around the open folders, in `/`, the home and `~/.gemini`, and denies it by name, except names with characters other than letters, digits and `_.@+-`. The tool schemas the CLI writes to `~/.gemini/antigravity-cli/mcp` stay readable, it needs them.
- With a workspace `read_file`, `write_file` and `edit_file` work below `/workspace`, and `read_file` below `/packages`, through permission rules only. It must never be the working directory or an `--add-dir`: this version runs MCP servers and hooks from its project folders and includes any file that `@[x](path)` in their `AGENTS.md` or rules names, its own sign-in too. There is no search tool; `workspace_grep` and `rg` in `workspace_shell` do that. `command(*)` stays denied.
- `@path` and `/command` in a message are text.
- A tool call may take `Turn.MCP.CallTimeout`, so waiting for an approval does not end the run.

## Limits

- **It passes on 10,240 bytes of one answer.** A longer one goes into a file `guard.js` refuses, and the model gets an empty text that is not marked as failed. No setting of the CLI for it is known, so `Info.Answer` is 10,000.
- The CLI goes on without the hook when it fails or takes over 30 s. Then the rules alone hold: a path none of them names is refused too, but by ending the turn, and the CLI may report that call and others of the moment as done, without an output, so the host's tripwire ends the run as failed (DECISIONS 244, 246). This did not happen in any run of the pinned version.
- Its container reaches any public host on port 443: no list of the hosts it needs is recorded yet.
- Its web search, plans and subagents have no rule. They use the same Google service as the conversation.
- It reports usage per step, the tokens from the cache apart from the input (real chats: thirty times as many from the cache as in the input; the run in `testdata` is from a scripted model, whose numbers prove nothing here), but no model name and no time when a limit resets; on a used-up limit it retries for some minutes first.
- The CLI sends Google its own usage data. The owner can turn that off in the Antigravity account.
- A used-up plan was recorded with an API key's error. The words for a subscription may differ and would then read as a failed run.

`testdata/` is output of the real CLI (1.5.29) against a scripted model. To move to a new version change the version, the release address and both checksums, look again at what a hook may answer (this version takes `{}` for a refusal, later ones do not), record the files again and run `TestITExternalAgent` and `TestITWorkspaceIsData` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
