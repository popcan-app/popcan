# antigravity

The adapter of the Antigravity CLI (`agy`), Google's own CLI, unmodified and signed in by the owner.

## Guarantees

- The program is the published release archive at a pinned version, downloaded on the owner's server when the owner adds the agent; the binary inside is checked against a pinned SHA-256. Popcan's images do not contain it.
- The owner signs in on Google's page; `agy login --no-browser` prints it and takes the code. Popcan runs `agy login --status` and reads only its exit code.
- Popcan's tools are the only MCP server of a run. The CLI cannot drop its built-in tools, so rules deny commands, writes, web pages and the container's files, the run's own files among them; the CLI itself protects its sign-in. Before each run `start` lists what lies around the folders the CLI may read, in `/`, the home and `~/.gemini`, and denies all of it by name. The tool schemas it writes to `~/.gemini/antigravity-cli/mcp` stay readable, it needs them.
- With a workspace `read_file`, `write_file` and `edit_file` work below `/workspace`, and `read_file` below `/packages`, through permission rules only. It must never be the working directory or an `--add-dir`: this version runs MCP servers and hooks from its project folders and includes any file that `@[x](path)` in their `AGENTS.md` or rules names, its own sign-in too. There is no search tool; `workspace_grep` and `rg` in `workspace_shell` do that. `command(*)` stays denied.
- `@path` and `/command` in a message are text.
- A tool call may take `Turn.MCP.CallTimeout`, so waiting for an approval does not end the run.

## Limits

- A file that no rule names, because it appeared after the run began, is refused too, but by ending the turn. The CLI then sometimes reports the refused read, and others of that moment, as done, without an output, and the host's tripwire ends the run as failed. No such file was opened in any repetition (DECISIONS 244).
- Its container reaches any public host on port 443: no list of the hosts it needs is recorded yet.
- Its web search, plans and subagents have no rule. They use the same Google service as the conversation.
- It reports usage per step but no model name and no time when a limit resets; on a used-up limit it retries for some minutes first.
- The CLI sends Google its own usage data. The owner can turn that off in the Antigravity account.
- A used-up plan was recorded with an API key's error. The words for a subscription may differ and would then read as a failed run.

`testdata/` is output of the real CLI (1.5.29) against a scripted model. To move to a new version change the version, the release address and both checksums, record the files again and run `TestITExternalAgent` and `TestITWorkspaceIsData` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
