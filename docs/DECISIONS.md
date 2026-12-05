# Decisions

Numbered and dated; a later decision supersedes an earlier one by number, never by silent edit (docs/RULES.md WORK-6).

## 1. A fresh repository, PLAN.md with its overrides (2026-12-05)

Popcan is written fresh in `popcan-app/popcan` (private). The workspace `PLAN.md` "Overrides 2026-12-05" beat the rest of that plan; this repository's `docs/PLAN.md` is the living plan for it. Nothing is migrated from earlier projects.

## 2. The device is reached through a sidecar in its network namespace, never adb (2026-12-05)

The system app serves its protocol on abstract unix sockets (`@popcan.device`, `@popcan.packages`, …), which are scoped to the network namespace and admit uid 0. A sidecar container started with `NetworkMode: container:<android>` runs `popcan sidecar` as root (all capabilities dropped) and connects to them directly; the server talks to the sidecar over the internal Docker network with a per-device bearer token. No adb, no Frida, no scrcpy. Screen frames come from `display.screenshot` until the device image offers a stream (requested from the device session).

## 3. Popcan owns its device protocol client for now (2026-12-05)

The device repository has no importable Go package yet, and private Go modules between repositories need a decision of their own (RULES REL-3). `internal/deviceapi` implements the client against `device/docs/PROTOCOL.md`. When the device repository publishes a `proto` package, Popcan switches to it and deletes its own (MOD-10).

## 4. Web panel in `web/`, vendored siblings in `web/vendor/` (2026-12-05)

The panel is the Bun workspace member `web/` (not `apps/web`, as the task asked for `web/`). label and translations are vendored under `web/vendor/` so a root `vendor/` directory never switches Go into vendor mode. CI therefore needs no checkout of label or translations, only formula.

## 5. Own OpenAPI → TypeScript generator (2026-12-05)

`openapi-typescript` needs the TypeScript compiler API, which TypeScript 7 (the native compiler pinned here) does not ship. `internal/apigen` turns huma's OpenAPI 3.1 document into `web/src/api/api.gen.ts`: types plus one function per operation. No `openapi-fetch` either; `web/src/api/request.ts` is the only fetch wrapper.

## 6. Coverage manifest generated from the label Pages stories (2026-12-05)

`scripts/label.sh` also writes `web/vendor/label/pages.json`: every `Pages/*` story and every interactive control (a JSX element with an `on…` handler, named by its tag, handler and visible label). `docs/COVERAGE.md` has one row per entry; the bun test fails on a missing row. The control list is heuristic but deterministic.

## 7. The setup link goes to stdout, not the log (2026-12-05)

The first start without an owner prints a one-time setup link (24 h) to stdout. Logs never carry tokens (SEC-3). `popcan setup-link` and `popcan recover-link` print new links from the server's console; a recovery link also ends every session.

## 8. JSX in props allowed in the panel (2026-12-05)

`react-perf/jsx-no-jsx-as-prop` is off for `web/src/**/*.tsx` only (an `overrides` entry). The kit's API takes icons and slots as JSX props everywhere; memoizing each one by hand in an app adds noise the React Compiler era does not need.

## 9. Traffic core is pure; the sidecar owns the sockets (2026-12-05)

`internal/traffic` holds the per-device CA (ECDSA P-256, ten years, leaves for 90 days from a bounded LRU), the ClientHello reader, decrypt policies and the flow ring, with no I/O. The transparent listener runs inside each device's sidecar (it shares the Android network namespace and reads `SO_ORIGINAL_DST`) and asks the server for a decision per connection. Decryption needs both a policy (`always`, or `task` with an open window tied to a slot lease, at most 30 minutes) and the owner's consent for that app. Pinning is inferred only from client TLS alerts (two within ten minutes), never from resets; a pinned host passes through. Flow headers that carry credentials are redacted before they are stored, bodies are capped at 256 KiB, and the ring keeps 2000 flows in memory only.

## 10. Server joins over direct TLS 1.3 until the relay lands (2026-12-05)

`contracts/join` assumes a transport that authenticates both Ed25519 endpoint keys. Until the relay exists, `internal/peers` uses a plain TLS 1.3 connection: each server presents a self-signed certificate for its endpoint key (kept in the database), the main server requires a client certificate, and the joiner pins the token's main key. The listener (`link.joinListen`, default `:7443`) is open only while a sync token or a pending join is live. Address hints come from `link.joinAddress`; the joiner may also type an address. The maintainer chose iroh for the relay (hole punching, hosted iroh-relay with tickets from an edge), so the same frames later move to an iroh connection on ALPN `popcan/join/1`; the TLS path stays for servers on one network.

## 11. Scripts run in goja, transpiled by esbuild's Go API (2026-12-05)

Skills and their tests are TypeScript run inside the server. `github.com/dop251/goja` (pure Go, ES2017+ with async functions, interruptible, no cgo) runs them; `github.com/evanw/esbuild` (`pkg/api.Transform`, pure Go, no binary download) strips types file by file to CommonJS. A fresh runtime per call keeps runs isolated. goja has no heap limit, so `scripthost.HeapGuard` interrupts every running script when the process heap passes a cap; values crossing the host boundary are JSON with byte caps. Type checking on save (`tsgo`) is not done yet: TypeScript 7 ships no in-process API, and running a binary per save is left for later (QUESTIONS).

## 12. Agent tools sit on consumer-side contracts; the sandbox is a container behind an interface (2026-12-05)

The agent platform is built while the device fleet is built elsewhere, so `internal/agenttools` holds the contracts it consumes: `Devices`, `WebContent` and `Sandbox`, with nil-safe fallbacks that answer `ErrUnavailable` and a conformance suite in `agenttoolstest`. The coordinator wires the fleet, the web content API and the sandbox backend to them.

The device terminal is a closed catalog (`agenttools/terminal`): typed parameters, positional arguments, the device API maps each command id to its own operation; no shell string ever reaches a device (SEC-13). The sandbox is a separate container (PLAN §10.4.4): non-root uid, read-only rootfs with a tmpfs workspace (≤ 512 MiB), `CapDrop ALL`, no `docker.sock`, not on `popcan-devices`, egress only through the server's fetch policy, image from the `sandbox.image` setting, off unless `sandbox.enabled`. Its commands are free-form but reach neither devices nor hosts, which is how SEC-13 holds. `agenttools/sandbox.Runner` enforces the request limits; the Docker backend that creates the container is left for the devices provider work, which owns the Docker client (one Docker client, MOD-10).

HTTP requests go through `agenttools/fetch`, whose dialer checks the address it actually connects to (DNS rebinding cannot reach private ranges) and re-checks every redirect. `golang.org/x/image` adds WebP decoding and good resampling for the image tools; it is the Go project's own module.

## 13. Skills declare their functions at runtime with `fn()` and `s.*` schemas (2026-12-05)

A skill's registry comes from a describe pass (PLAN §8.8.1): goja evaluates the module with every host call refused and the clock frozen, and collects the exports wrapped in `fn(spec, impl)`, whose `params` and `returns` are built with `s.*` helpers that produce plain JSON Schema. That gives MCP its input schemas, runtime validation of params (`scripthost.Validate`) and an exact list of needs without parsing TypeScript; a scan of TypeScript declarations was rejected because it cannot see runtime values and would need the TypeScript compiler, which TypeScript 7 does not ship as a library.

## 14. One branch; an approval is bound to the skill's tree hash (2026-12-05)

Skills live in a go-git repository (`github.com/go-git/go-git/v5`, pure Go; it brings go-billy and SSH helpers it needs for remotes, which are not used yet). Instead of draft branches, every save goes to the single branch and every function of a changed skill becomes pending: agents and tokens can save, but only the owner approves, and unapproved versions never run for anyone but the owner. Binding approval to the whole skill tree rather than one function's text is the precise choice: a helper change can change any function. Draft branches, a remote mirror and cross-skill imports are left for later (QUESTIONS).

## 15. One toolbox serves MCP and the built-in agent; MCP is stateless with bearer auth (2026-12-05)

`internal/toolbox` holds every agent tool once: a name, a JSON Schema checked by `scripthost.Validate` before the call, the scope it needs and whether it changes anything. `internal/mcp` and `internal/agent` both list it filtered by the caller's scopes, so a token, the agent and the owner see exactly the tools their scopes allow and a tool outside them cannot be called even by name. MCP uses the official SDK (`github.com/modelcontextprotocol/go-sdk`, MIT/Apache-2.0; it brings `google/jsonschema-go`, `segmentio/encoding`, `yosida95/uritemplate`, `x/oauth2` and `x/time`, all MIT or BSD) in stateless streamable HTTP mode: each POST is authenticated with its own bearer token (`pc_…` with scope `mcp.use`, or the owner's session as a bearer), so a session id can never carry one client's rights to another. Cookies are never read at `/mcp`, which is why the SDK's localhost DNS-rebinding guard is turned off: it would reject the panel behind a local reverse proxy and protects nothing a browser could exploit without the token. The built-in agent never gets more than the scopes the owner turned on for it (decision 16).

## 16. The built-in agent talks to Anthropic over net/http and holds only owner-chosen scopes (2026-12-05)

The agent's Anthropic client is about 250 lines over `net/http` instead of the official Go SDK: the server needs one endpoint, must control retries, size caps and error text (no provider body or key may reach a log or an error), and the tool loop works on a provider-neutral block type so other providers can follow. Requests use API version `2026-10-21`, automatic prompt caching and, where the model supports it, server-side refusal fallbacks; no sampling parameters, since that version rejects them. Unknown response blocks (thinking, fallback markers) are stored and replayed byte for byte, and tool results keep their images in the stored history, because the provider rejects or drops reasoning when earlier turns are edited; chats are capped in size instead. The agent's tools are the toolbox filtered by scopes the owner turns on in settings (`agent.deviceControl`, `agent.httpFetch`, and the sandbox switch); the base set is read-only devices, approved skills, widgets, memory and Inbox notes. Consent to an external model is the owner-only setting `agent.consent`, checked before every message and task run (SEC-12).

## 17. Agent pages follow the vendored kit and show tokens rather than money (2026-12-05)

The Skills, Tasks, Agent, Agent data and Usage pages are built on the label commit vendored in `web/vendor/label`, which is older than some of the stories (no `Callout`, `CodeEditor`, `SkillReview` or schedule events yet); where a story uses a newer component the page uses the vendored one (`CodeView` for the editor, a trigger select beside `ScheduleEditor`) and catches up when label is re-vendored. Usage reports tokens, requests, cache reads and seconds, not dollars: Popcan keeps no price table, and a guessed cost would be shown as a decision the owner relies on. The Agent page's MCP section creates scoped tokens with `tokens-create` and shows each once; listing and revoking them waits for a token list endpoint in the auth area. Pending strings live in `web/src/i18n/pending/{agentp,agentdata,skillsp,tasks,usage}.json`; the `agentp` and `skillsp` namespaces avoid clashing with the vendored `agent.*` and `skills.*` keys of the same names.
