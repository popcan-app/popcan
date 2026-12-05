# usage

Daily usage counters: model tokens (input, output, cached, requests) per provider and model, and the same per source (a chat, a task or an MCP client); skill runs with failures and seconds; MCP client requests; device seconds.

## Guarantees

- One row per day, kind, subject and model; recording is an upsert that only adds. Negative amounts count as zero.
- Days are calendar days in the location given to `New`; `TokensToday` (the agent's daily budget) resets at local midnight.
- Bounded: at most 2000 rows per day. Once a day is full, a new subject is folded into `other`, so totals stay right while detail is capped. Rows older than 400 days are removed by `Prune`. Reports cover 1 to 90 days and return at most 2000 grouped rows.
- Labels and subjects are cleaned single lines of 80 runes; no message content is recorded, only counts.
- Cost is not computed: providers' prices change and are not known to the server (see `docs/QUESTIONS.md`).

## API

`usage-get` (`usage.read`): `GET /api/v1/usage?days=N` with grouped rows, a per-day model series, today's tokens and the configured daily budget.
