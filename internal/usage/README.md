# usage

Daily usage counters: model tokens (input, output, cached, requests) per provider and model, and the same per source (a chat, a task or an MCP client); skill runs with failures and seconds, and the tokens of the models a skill called on the same row (its requests stay the number of runs); MCP client requests.

## Guarantees

- One row per day, kind, subject and model; recording is an upsert that only adds. Negative amounts count as zero.
- Days are calendar days in the location given to `New`; `TokensToday` (the agent's daily budget) resets at local midnight.
- Bounded: at most 2000 rows per day. Once a day is full, a new subject is folded into `other`, so totals stay right while detail is capped. Rows older than 400 days are removed by `Prune`. Reports cover 1 to 90 days and return at most 2000 grouped rows.
- Labels and subjects are cleaned single lines of 80 runes; no message content is recorded, only counts. The label of a chat is its title, often the owner's first words, so `ForgetChat` takes it when the chat is deleted; the counts stay, and the panel says that the chat was deleted. `Prune` takes the titles a stop of the server left behind.
- Cost is an estimate in micro-dollars, computed when tokens are recorded from the price in effect at that moment, and never again: another price, another list or the first day of a new price leaves past rows as they are. `saved` is what the cache saved against plain input, less the extra paid for writing to it; it can be negative. A model without a price costs nothing and the panel shows it as unpriced; a model listed with zero prices is free.
- Whose price holds (`table.go`): the owner's `usage.prices`, else that of popcan.app (`Config.Models`) which holds on the present UTC day, else the built-in table (`builtin.go`: Anthropic's list prices as published on 2026-12-30). A model is found by its exact name or a listed alias, never by a similar one; a price of the owner holds for all names of its model. For Antigravity alone the level of thinking at the end of a name is cut off when the whole name is unknown. A price is that of the maker, also when a compatible server of the owner gives its model the same name; a line `name 0 0` says that it is free.
- One request is priced by its size: a tier holds for the whole request, and what was read from and written to a cache counts for the limit. A sum of requests (a plan's agent, a usual task) takes the prices without tiers, since nobody knows how large each request was. A missing price of the cache is that of input, never 0 and never guessed.
- The owner's list has one model per line: `model input output [cacheRead [write5m [write1h]]]` in dollars per million tokens (up to 6 decimals, at most 10000), `#` for comments, at most 100 lines. An invalid list is ignored as a whole and reported as `pricesInvalid`. `FuzzParsePrices` covers the parser.
- Tokens an external agent used within the owner's plan (`Tokens.Plan`) count towards the daily token budget and have no cost and no savings; rows and days carry them as `plan`, and what they would have cost with a key as `worth`, which is in no cost and no budget.
- Advice (`advice.go`) is that of popcan.app for connections the owner has, in its order, without models their maker withdrew. The cost of a usual task comes from the price that holds here; without a task or a price there is none. After 60 days a line is `old`.
- The hint (`hint.go`) names the dearest chat of the last 7 days that was a small one (at most 10 requests and 8000 tokens written, at least $0.25, paid by key) and would have cost a third or less with the model advised for quick answers. It looks at the rows of this package and asks no model. It stays away for 7 days after `usage-hint-seen`, and for good with `usage.hints` off.
- Without popcan.app, or with a bundle that has no models, all of this works with the built-in table and without advice.
- Token counts per record are capped at 2^40 and costs are computed without overflow.
- `usage.monthlyBudgetUsd` (whole dollars, 0 for none) is shown against the month's estimated cost; it warns, it does not stop anything, and it adds up the costs recorded here. The daily token budget (`agent.dailyTokenBudget`) is what pauses the built-in agent.

## API

`usage-get` (`usage.read`): `GET /api/v1/usage?days=N` with grouped rows (tokens, cache writes, cost, saved), a per-day model series with cost, today's tokens and the daily token budget, the month's cost and budget, and the effective price table. `usage.cacheWarnBelow` and `agent.cacheTtl` are ordinary settings the Usage page edits.

`usage-models` and `usage-advice` (`usage.read`) list the models with the price that holds, whose it is and since when, with the sources of the published ones and their licences, and the advice. `usage-hint` and `usage-hint-seen` are the owner's session alone; the latter is no change, so the list of activity leaves it out. `Config.Counted` hears of the tokens of every request, for `internal/stats`.
