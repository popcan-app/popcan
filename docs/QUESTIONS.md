# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

The sign-in, setup and command palette strings are in `web/src/i18n/pending/`. Recommended: move them into `popcan-app/translations` as namespaces `auth`, `commands` and `app`, then delete the pending files.

## 2. Agent platform

- **Prices for Usage.** Usage shows tokens only. Recommended: add a small owner-editable price table per model in settings (input, output, cache read, cache write per million tokens) and show estimates labelled as such.
- **MCP token list.** The Agent page can create MCP tokens but not list or revoke them. Recommended: add `tokens-list` to the auth API (id, name, scopes, last use, no secret) and reuse it on Settings › Tokens and Agent › Connections.
- **Type checking skills on save.** Skills are checked by describing them, not by the TypeScript compiler. Recommended: run `tsgo --noEmit` against `skills-types` in a background job after each save and show its errors as problems, without blocking the save.
- **Draft branches and a remote mirror for skills.** Every save goes to one branch and makes the skill pending. Recommended: keep that until two people edit skills; add a push-only mirror to a remote the owner names when asked.
- **Other model providers.** The setting offers `openai-compatible`, but only Anthropic is implemented. Recommended: add an OpenAI-compatible provider on the same `agent.Provider` interface when a local model is wanted, and keep consent required for any non-local base URL.
- **Agent page strings.** `web/src/i18n/pending/{agentp,agentdata,skillsp,tasks,usage}.json` hold the new strings. Recommended: move them into translations, folding `agentp` into `agent` and `skillsp` into `skills`.
