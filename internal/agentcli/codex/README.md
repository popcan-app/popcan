# codex

The adapter of Codex, OpenAI's own CLI, unmodified and signed in by the owner.

## Guarantees

- The program is the npm package `@openai/codex` at a pinned version (Apache-2.0), downloaded on the owner's server when the owner adds the agent. The archive and the binary inside are checked against pinned SHA-256 sums; the archives were compared with the registry's SHA-512 when they were pinned. Popcan's images do not contain it.
- `codex login --device-auth` prints OpenAI's page and a code; the owner types the code there. The CLI keeps the sign-in in `~/.codex/auth.json` of its own volume. Popcan runs `codex login status` and reads only its exit code, and deletes the file when OpenAI refuses it.
- **No place to run anything.** `CODEX_EXEC_SERVER_URL=none` takes away the CLI's execution environment: commands, patches and images have nowhere to happen, whatever tool or setting asks. On top, the features with tools of their own are off, the sandbox is `read-only`, and approvals are `never`. A command or a file change that still succeeds ends the run.
- Newer models write JavaScript that calls the tools. It runs in the CLI's own engine without modules, network, files or process; only Popcan's tools, a clock and the readers of MCP resources are in it.
- It reads no settings, rules, `AGENTS.md`, skills, hooks, plugins or MCP servers but those of the command line (`--ignore-user-config`, `--ignore-rules`, `--strict-config`), and starts in the empty `/srv`. `AGENTS.md`, skills and prompts in its own home count even with these options, so `start` deletes them before every run; no run can write them. It has no workspace: it edits with Popcan's tools, among them `workspace_shell`, whose container has the draft and no sign-in.
- Popcan's tools are the only MCP server, required at start, so a run without them fails instead of going on.
- The run's token and the system prompt are read from files inside the container.
- Its container reaches `chatgpt.com` and `auth.openai.com` only.

## Limits

- **Models that call tools from JavaScript get 40,000 bytes of one answer**, with the middle cut out, whatever `tool_output_token_limit` says. The setting lifts it for the other models only, so `Info.Answer` is 32,000 for all.
- The CLI tells tokens once, at the end of an answer. A budget stops the next message, not the one that runs, and a cancelled answer is counted with the next one of that chat. When it was the first answer, the next one begins a new conversation and the cancelled one is never counted.
- It counts from the beginning of a conversation. The session Popcan keeps is `<thread>_<input>_<cached>_<written>_<output>`, so a resumed run counts only itself.
- The CLI finds Popcan's tools through its own tool search, it does not list them all to the model.
- The owner has to allow device codes in ChatGPT's security settings first. OpenAI calls a plan's sign-in in automation an advanced case for trusted machines and recommends API keys there; it wants one machine or one line of jobs per sign-in. Popcan may run several chats at once on one machine, and whether two runs that refresh the sign-in at the same moment get along was not checked.
- Not checked, because it needs an account: a real answer over `chatgpt.com`, a token refresh, and the words of every plan's limit.

`testdata/` is output of the real CLI (0.178.0) through `start` against a scripted model. To move to a new version change the version and all four checksums, record the files again, look at `codex features list` for new tools and run `TestITWorkspaceIsData` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`).
