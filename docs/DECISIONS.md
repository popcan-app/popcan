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

## 11. coder/websocket for WebSockets (2026-12-05)

The sidecar tunnels (`/v1/proto`) and the panel's screen stream need WebSockets, which the standard library lacks. `github.com/coder/websocket` (ISC, no dependencies, maintained, context-aware, `NetConn` for byte tunnels) is used instead of writing a frame parser for untrusted input ourselves or `gorilla/websocket`, which needs more glue for contexts and read limits.
