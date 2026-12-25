# closedlist

Calls of a caller that has a closed list of tools and nothing else (DECISIONS 277). Programs with a key of an MCP service (`internal/mcpservices`) and visitors of published pages (`internal/publish`, DECISIONS 294) use it.

## Contract

- A `Caller` always carries its list. A kind that is not from outside (`skills.Outside`), no id or no list id is refused.
- A `Tool` is an approved skill function or one of Popcan's ready tools (`toolbox.Box.Ready`), with a name and arguments the owner fixed. A caller that passes a fixed argument is refused, whatever its value.
- A function runs with its own approved rights. `Tool.Rights` is what the owner accepted for this list; a function that is no longer approved or may do more, or no longer takes a fixed argument, answers `ErrOwner` until the owner looks at it. Each call hands `skills` a list with this one function.
- `Limits` hold for all callers of one `Caller.List` together: a minute in memory, a day (UTC) in `list_calls`. `Limits.PerCaller` also holds one caller to a number a minute, and calls it refuses count for nobody else. A refused call does not count for the day, one refused because too much runs neither. Waiting for a run counts for the minute only.
- Runs are started with `ForTask` set to the list's id, so `internal/sendlimits` counts what they send apart from other work.
- `Call` waits up to `Deps.Wait`, then answers with the run's id; `Wait` goes on, follows a run that continued after the owner's answer, and knows only runs of the same caller.
- An `Answer` has a status, a result, an error and the kind of failure (`Failure`, for choosing the words; its details are never passed on). Steps, logs and traces stay inside.
