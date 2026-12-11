# antigravity

The adapter of the Antigravity CLI (`agy`), Google's own CLI, unmodified and signed in by the owner.

## Guarantees

- The program is the published release archive at a pinned version, downloaded on the owner's server when the owner adds the agent; the binary inside is checked against a pinned SHA-256. Popcan's images do not contain it.
- The owner signs in on Google's page; `agy login --no-browser` prints it and takes the code. Popcan runs `agy login --status` and reads only its exit code.
- Popcan's tools are the only MCP server of a run. The CLI cannot drop its built-in tools, so rules deny commands, writes, web pages and the container's files, the run's own files among them; the CLI itself protects its sign-in. The tool schemas it writes to `~/.gemini/antigravity-cli/mcp` stay readable, it needs them.
- `@path` and `/command` in a message are text.
- A tool call may take `Turn.MCP.CallTimeout`, so waiting for an approval does not end the run.

## Limits

- Its web search, plans and subagents have no rule. They use the same Google service as the conversation.
- It reports usage per step but no model name and no time when a limit resets; on a used-up limit it retries for some minutes first.
- The CLI sends Google its own usage data. The owner can turn that off in the Antigravity account.
- A used-up plan was recorded with an API key's error. The words for a subscription may differ and would then read as a failed run.

`testdata/` is output of the real CLI (1.5.29) against a scripted model. To move to a new version change the version, the release address and both checksums, record the files again and run `TestITExternalAgent` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
