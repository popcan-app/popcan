# claude

The adapter of Claude Code, Anthropic's own CLI, unmodified and signed in by the owner.

## Guarantees

- The program is `@anthropic-ai/claude-code` at a pinned version, installed from npm on the owner's server when the owner adds the agent and checked against the SHA-256 of Anthropic's release manifest. Popcan's images do not contain it.
- The owner signs in on Anthropic's page; `claude auth login` prints it and takes the code (the panel carries both, or a terminal). Popcan runs `claude auth status` and reads only its exit code; it never opens the CLI's files and never calls Anthropic for it.
- A run has no tools but Popcan's and the CLI's `ToolSearch`, which loads them by need: `--tools ToolSearch`, `--strict-mcp-config`, `--permission-mode dontAsk` with `mcp__popcan` allowed, no settings, skills, memory files or connectors. `--bare` is not used: it ignores the owner's sign-in.
- The names of Popcan's tools stand in the system prompt (`Turn.Tools`): the CLI lists deferred tools in an attachment, and those are off. A call of `ToolSearch` is no step in the chat (DECISIONS 582).
- With a workspace it also has `Read`, `Edit`, `Write`, `Glob` and `Grep`, confined to `/workspace`, and to reading in `/packages`, by `--restricted`, `--add-dir` and permission rules. It starts in the empty `/srv` and reads only the settings Popcan passes, with hooks off, so `.claude/`, `.mcp.json`, `CLAUDE.md`, skills, commands, plugins and `.env` in the workspace do nothing. `Bash` stays denied: commands go through Popcan's `workspace_shell`, in a container without the sign-in.
- The CLI's own kill switches are set even for tools `--tools ""` already hides (artifacts, cron, workflows, bundled skills, WebFetch, MCP tasks, subagents), remote feature flags and organisation memory are off, and a resumed session takes the current system prompt (`--system-prompt-snapshot off`). Its caches and logs live in the run's `/tmp`.
- `@path` in a message does not attach files of the container (`CLAUDE_CODE_DISABLE_ATTACHMENTS`), which keeps the sign-in file out of the model; a message that starts with `/` is text, not a command.
- Its container reaches `api.anthropic.com`, `claude.ai`, `claude.com` and `platform.claude.com` only, from the list in Anthropic's network documentation; what that list has for telemetry, connectors, plugins and updates is off.
- A tool call may take `Turn.MCP.CallTimeout`, so waiting for an approval does not end the run.
- The decoder reads `stream-json` with partial messages: usage per model call, plan limits with their reset time, and no error text.

`testdata/` is output of the real CLI (2.1.332) against a scripted model. To move to a new version change `version` and both checksums, record the files again and run `TestITExternalAgent` and `TestITWorkspaceIsData` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
