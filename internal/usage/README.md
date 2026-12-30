# usage

Daily usage counters: model tokens (input, output, cached, requests) per provider and model, and the same per source (a chat, a task or an MCP client); skill runs with failures and seconds, and the tokens of the models a skill called on the same row (its requests stay the number of runs); MCP client requests.

## Guarantees

- One row per day, kind, subject and model; recording is an upsert that only adds. Negative amounts count as zero.
- Days are calendar days in the location given to `New`; `TokensToday` (the agent's daily budget) resets at local midnight.
- Bounded: at most 2000 rows per day. Once a day is full, a new subject is folded into `other`, so totals stay right while detail is capped. Rows older than 400 days are removed by `Prune`. Reports cover 1 to 90 days and return at most 2000 grouped rows.
- Labels and subjects are cleaned single lines of 80 runes; no message content is recorded, only counts. The label of a chat is its title, often the owner's first words, so `ForgetChat` takes it when the chat is deleted; the counts stay, and the panel says that the chat was deleted. `Prune` takes the titles a stop of the server left behind.
- Cost is an estimate in micro-dollars, computed when tokens are recorded from the price table in effect then: input, output, cache reads and cache writes (at the 5-minute or 1-hour price the request used) per million tokens. `saved` is what cache reads saved against plain input minus the extra paid for cache writes; it can be negative. A model missing from the table costs nothing and the panel shows it as unpriced; a model listed with zero prices is free. Changing prices never rewrites past rows.
- Prices: a built-in table of Anthropic list prices (`BuiltinPrices`, as published on 2026-12-30; cache writes at 1.25× input for 5 minutes and 2× for an hour) overridden by the owner's `usage.prices` setting, one model per line: `model input output [cacheRead [write5m [write1h]]]` in dollars per million tokens (up to 6 decimals, at most 10000), `#` for comments, at most 100 lines; missing cache prices default to 0.1×, 1.25× and 2× input. An invalid list is ignored as a whole (the built-in table applies) and reported as `pricesInvalid`. `FuzzParsePrices` covers the parser.
- Tokens an external agent used within the owner's plan (`Tokens.Plan`) count towards the daily token budget and have no cost and no savings; rows and days carry them as `plan`.
- Token counts per record are capped at 2^40 and costs are computed without overflow.
- `usage.monthlyBudgetUsd` (whole dollars, 0 for none) is shown against the month's estimated cost; it warns, it does not stop anything. The daily token budget (`agent.dailyTokenBudget`) is what pauses the built-in agent.

## API

`usage-get` (`usage.read`): `GET /api/v1/usage?days=N` with grouped rows (tokens, cache writes, cost, saved), a per-day model series with cost, today's tokens and the daily token budget, the month's cost and budget, and the effective price table. `usage.cacheWarnBelow` and `agent.cacheTtl` are ordinary settings the Usage page edits.

`usage-models` and `usage-advice` (`usage.read`) are for the prices and the advice popcan.app publishes (`Config.Models`, `Config.Advice`) and answer 501 `not-built` for now. `Config.Counted` hears of the tokens of every request, for `internal/stats`.
