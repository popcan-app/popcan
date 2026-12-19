# capacity

How many jobs the server runs at once: skill runs, agent chats and views being drawn. Pure apart from `OS`, which reads `/proc`.

- `Parallel(host)` is `clamp(1, 5, min((memMiB - phoneMiB - 2048) / 1024, cpus - 1))`: a GiB for each job above the phone and 2 GiB for the server, and one processor for each job but one. `phoneMiB` is the phone's memory limit, or 1536 MiB when it has none. A host whose memory is unknown gets 4, today's fixed pool, within the processor bound.
- `Service.Check` reads the host, the phone and Linux PSI again (`Run` does it every 10 s). While memory `some avg10` is above 20 % or processor `some avg10` above 40 %, one job fewer runs, never fewer than one; the limit comes back after 2 minutes below both. A host without `/proc/pressure` keeps the static value.
- `Service.Set` takes the owner's setting `limits.parallel` (`auto` or 1 to 5). A number wins over the host and over pressure; anything else is `auto`.
- `Sem` is a first-come-first-served semaphore whose limit is a function. A lower limit stops nobody who is in; it lets nobody new in until enough have left. A higher one lets waiters in at once (`Service` wakes every `Sem` it made). `TryAcquire` never jumps the queue.
- `Service.Runs()` is the semaphore of skill runs (`runs.Config.Units`): a run takes a unit only after it holds its leases, never while it waits for one, and a run with its leases waits for a unit at most as long as for a lease (2 minutes, then `queued-timeout`). `Service.Views()` bounds the skills drawn at once (`views.Deps.Lanes`). `Sem(Half)` bounds the runs that wait for an event (`internal/app/hooks.go`). The agent reads `Limit` for its chats: an external agent counts twice, and the owner's own chat may go one above the limit (`agent.Deps.Limit`). Each of these is a separate count; none waits on another, so none can hold up another.
- There is no priority queue: order stays that of each queue.
- `GET /api/v1/system/parallel` (`settings.read`) answers the limit, what the host allows, the setting, the back-off, the pressure figures, the host's memory and processors, the phone's share and the runs and views going on now.
