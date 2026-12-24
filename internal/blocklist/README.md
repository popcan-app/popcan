# blocklist

DNS block lists (DECISIONS 53): parsed from what their publishers serve, normalized, hashed, stored and fetched daily.
A SEC-2 package: list bodies are untrusted.

- `Parse(r)` reads hosts files (`0.0.0.0 a.example.com b.example.com`, any IP literal first), plain domain lists (one
  name per line) and adblock domain rules (`||a.example.com^`, nothing after the `^`). Comments (`#`, `!`, `[...]`),
  blank lines, IP literals, single-label names, `localhost` and friends, and anything that is not a valid lower-cased
  domain (labels of letters, digits, `-` and `_`, 1 to 63 bytes, at most 253 in all) are skipped; lines longer than
  4 KiB are skipped whole. Names are lower-cased with a trailing dot removed, deduplicated and sorted.
- Caps: at most `MaxBytes` (32 MiB) read and `MaxDomains` (500000) domains, else `ErrTooLarge`. Parsing is linear in
  the input and never panics (`FuzzParse`).
- `List.Encode()` is the normalized form pushed to sidecars: one domain per line, each ending in `\n`, sorted, no
  duplicates. `List.SHA256` is the hex SHA-256 of that encoding, so equal sets hash equal whatever the source order.
- `Decode(r)` accepts only the normalized form (strictly ascending valid domains, every line terminated, same caps) and
  is what a sidecar runs on a pushed body (`FuzzDecode`: whatever it accepts re-encodes byte for byte).
- `Fetcher.Fetch` GETs one `Source` (`http` or `https`, no user info, id `[a-z][a-z0-9-]{0,31}`) with the injected
  `http.Client`; a non-200 answer or a transport error is `ErrFetch`, a bad source `ErrSource`. A body with no domain
  (an HTML error page, a captive portal, an empty answer) or fewer than a tenth of `Fetcher.Previous(id)` (the saved
  copy's count) is `ErrShrunk`, which is also `ErrFetch`, so the caller keeps its saved list. `FetchAll` reports every
  source to the sink in order.
- `Run(ctx, Schedule, sink)` polls every `Poll` (default 1 min) and fetches only the sources `Enabled` names, each when
  `Every` (default 24 h) has passed since its last success or `Retry` (default 1 h) since its last failure, until the
  context ends. `Fetched` is asked at every poll, so a newer copy saved by a restart or by `Refresh` moves the next fetch
  out; a source `Refresh` failed on is fetched by `Run` `Retry` after the next poll, also when its saved copy is recent.
- `Run` and `Refresh` take turns: a fetch and the recording of its answer are one step, so an older failure never overwrites a newer list.
  Whoever waits for its turn stops when its context ends, and `Run` looks again when its turn comes, so it does not repeat what `Refresh` just did.
- `Refresh(ctx, enabled, sink)` fetches the named sources now, in order; the server calls it in service time
  (`internal/upkeep`) and runs `Run` with `Every` a week, so a new list is fetched at once and a failed one is retried,
  but a refresh waits for the window.
- `Dir` keeps the latest normalized list per id as `<id>.txt` (written to a temporary file and renamed, mode 0600
  directory 0700) and loads it back through `Decode`; `Fetched(id)` is the file's modification time and `Count(id)` its
  number of domains (zero for both when there is none).

The server's sources are chosen in `internal/app/egress.go` (DECISIONS 57, 226), and only the lists the owner turned on in
the DNS settings are fetched.
