# traffic/sketch

Turns captured bodies into short contracts an agent can read, and finds values in them.

- `Endpoint(method, host, url)` is the key flows of one call share: method, host, the path with id-like segments (digits, UUIDs, hex of 8 or more with a digit, base64-ish of 20 or more with a digit) as `{id}`, and the sorted query keys without values.
- `Decoded(flow, resp)` undoes the body's `Content-Encoding` through `traffic/decode`.
- `Of(part, Options)` sketches one body. JSON becomes a contract with a sample: arrays as `[N×T]` with T merged from the first 20 elements, fields missing in some elements marked `?`, unions joined with `|`, up to five short distinct strings shown as an enum, recognised formats (`url`, `uuid`, `iso-date`, `email`), depth 6 (`{…}` below), 40 keys per object (`…+K keys`). A contract longer than `Options.Max` keeps the names of its outer fields and loses the insides of the largest ones first (`fit.go`); `OfValue` does the same for a value `Select` found. With `Samples`, leaves show their first real value (strings cut at 40 runes); without, only types. Forms list their keys (and values with `Samples`), HTML its title and size, images their type and dimensions, NDJSON and SSE the shape of the first event and the event count, everything else `binary <type> <size>`. `Shape` hashes the contract without samples or enums, so it changes only when the shape does.
- `Merge(parts, Options)` merges many bodies of one endpoint; with `Presence`, optional fields show how often they appeared (`image?62%`).
- `Grep(re, part, limit)` finds an RE2 pattern in a body: the JSON path of each matching leaf (`$.items[3].title`), the form key, or the text offset, with up to 80 bytes of context on each side. `Select(value, path)` reads `$.a.b[2]`, `$.a["k"]` and `$.items[0:3]`.
- `Fields(value)` lists the fields of a JSON body with a path each, without credentials, and `Near(Words(pattern), name)` says how close a name is to what somebody searched for.
- `FindSecrets(text, old)` finds keys, tokens and passwords written into a file and not into the one it replaces, by the same names and shapes, with the line and kind of each; a push over git is refused for them. The value is for comparing only, never for a message.

## Guarantees

- Values are real except credentials (DECISIONS: agents see live data): fields whose name has a password, token, secret, OTP, session, auth, cookie, API key, PIN or CVV word, and JWTs and bearer values anywhere, are shown as `‹redacted›`, never searched by `Grep` and replaced by `Masked`; `MaskURL` does the same for query parameters and `MaskForm` for a form body (empty when the body is not a form). The ring already redacts `authorization`, `cookie`, `set-cookie`, `proxy-authorization` and `x-api-key` headers.
- Bounded: at most 4096 values go into one shape, rendering stops past the budget, and `Fit` cuts on a rune boundary. A contract fits `Options.Max` (`MaxContract` 1200 bytes for a full one, `MaxLine` 140 for a digest line); `TestBudgets` checks it on random bodies. `FuzzSketch` covers `Of`, `Grep` and `Merge`.
