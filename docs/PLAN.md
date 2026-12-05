# Plan

The living plan of this repository. The workspace `PLAN.md` (with its overrides of 2026-12-05) is the source; this file says what is done here and what is next.

## Goals

Every screen of label's `Pages/*` stories working against a real backend (tracked in `docs/COVERAGE.md`), devices from `device:16` driven only through the device API, parallel agent work on virtual displays, an always-on MITM that decrypts only chosen apps, and an agent platform (MCP, typed TypeScript skills, scripts, widgets, scoped tools).

## Non-goals

Email, SMS, phone numbers and calls (external integrations, TODO), VPN provider sign-ins, Frida, multi-owner use.

## Phases

1. Skeleton: module, `popcan` CLI, config (two env vars), SQLite + goose + sqlc, owner sign-in (password, passkeys, setup and recovery links), API tokens with scopes, settings in the database, huma OpenAPI and the generated TypeScript client, the panel shell on label with routes for every section, translations, the coverage matrix and its test — **done**
2. Devices through the device API: Docker provider, sidecar, protocol client, screen, input, UI tree, apps, files, notifications — in progress. Done: `internal/deviceapi` (client, fake device), `internal/sidecar` and `popcan sidecar`, the `devices` contract with `devicestest`, `devices/docker` (Engine API, `it` tests) and `devices/fake`, `internal/fleet` (table, lifecycle, connection pool, events, shell counts), `devicesapi` (devices, snapshots, state and settings, displays, screenshots, input, UI tree, apps, packages, notifications, the display stream over WebSocket), `images/popcan`, and the Devices and Apps pages. Limits: the stream polls `display.screenshot` (up to 15 fps, JPEG transcoded on the server) until the device's `@popcan.screen` H.264 socket lands; the Devices page has no agent badge, take-over, mode, sound, camera or location switches; the Apps page has no storage, permissions, special access, extras, force stop, enable/disable or update; files, logs, clipboard, app data and the `mitm` listener in the sidecar are next
3. Displays, slots and leases — core and API done (`internal/slots`, `slotsapi`); wiring to the fleet's display ops is next
4. Network: MITM with per-app decryption, routes, DNS, VPN exits — server core done (`internal/traffic`: CA and leaves, ClientHello reader, policies with task windows, pinning evidence, flow ring; `internal/network` and `trafficapi`); `internal/mitm` is the transparent proxy the sidecar runs (`SO_ORIGINAL_DST`, splice or terminate, HTTP/1.1 capture, pinning evidence); `internal/routing` and `netapi` hold DNS, WireGuard exits and routing rules. Next: start `mitm` in the sidecar, compile rules to `net.routes.set`, the sidecar DNS resolver and WireGuard exits, and the Internet page on label 4ab2bc4, which now ships `RoutingRuleEditor`, `VpnConnectionCard` and `DnsStats`
5. Agent platform: MCP, skills, script host, agent tools, web content API, built-in agent — core done: `internal/scripthost` (goja + esbuild, limits, describe and test passes), `internal/skills` (go-git repository, function registry, owner review bound to the tree hash, tests with fixtures, example skills), `internal/runs` and `internal/tasks` (bounded run queue, cron and event triggers), `internal/toolbox` and `internal/mcp` (one scoped toolbox, stateless streamable HTTP at `/mcp` with `pc_` bearer tokens), `internal/agent` (stored chats, Anthropic Messages API over net/http, tool loop, consent, daily token budget), `internal/usage`, `internal/agentdata` and `internal/widgets` (shown on the Overview as the `agents` home source), and the Skills, Tasks, Agent, Agent data and Usage pages. Limits: devices, web content and the sandbox are consumer-side interfaces answering "unavailable" until the fleet, `internal/webcontent` and a Docker sandbox backend are wired to them in `internal/app/agent.go`; Usage shows tokens, not money (no price table); the Agent page has one provider (Anthropic) and no subscription sign-in or prompt rules; Skills has no remote push, artifacts or draft branches; skill sources are not type-checked on save; the Tasks schedule preview uses the browser time zone while the server schedules in its own
6. Product surfaces from the Pages stories — server and pages done for Inbox (`internal/inbox`), Stash (`internal/vault`), Wallet (`internal/wallet`), Backups (`internal/backup`), Settings (`internal/admin`, settings, sessions, tokens, looks, export, reset), Overview (`internal/home`: widget sources and the owner's layout), Contacts and Calendar (`internal/contacts`, `internal/calendar`, vCard and iCalendar import); Mail and Numbers show that they need an external integration. Device-side parts wait for the device platform behind interfaces: notifications into the Inbox and replies, device snapshots, contact and calendar sync, Wallet actions; agent-made widgets wait for phase 5. See docs/COVERAGE.md
7. popcan.app link: news, achievements, relay/DDNS client, multi-server join — server join done over pinned TLS 1.3 (`internal/peers`, `peersapi`, `contracts/join`); relay and DDNS wait for the portal's relay; news, achievements and support read from signed `contracts/bundle` documents with rollback refused (`internal/link`, `link/portal`), switchable off, waiting for the production root key and the server's popcan.app ID (docs/QUESTIONS.md)

## Verified end to end

`go test -tags it ./internal/devices/docker/` against `ghcr.io/popcan-app/device:16` in a Linux VM with binderfs (2026-12-05): provider conformance (create, hostile specs, lifecycle with events and snapshots, update, delete) and a boot test that reaches the device API through the sidecar, creates a display, lists apps, launches one, takes screenshots and taps. One earlier run timed out waiting for the device API and did not reproduce in two later runs.

## Next

1. Use `ready` and `device.ready` from the device API instead of polling once the device image ships them; drop the `wait:false` fallback for taps on Popcan displays when the device fix lands.
2. Translations: switch to its `scripts/vendor.sh` with the typed `gen/ts` target; move `web/src/i18n/pending` into `auth` and `commands` namespaces; build kit `labels` from `ui.<component>.<prop>` using the `<component>Labels` consts label 5916b13 exports.
3. Internet page on `netapi` and `trafficapi`; start `mitm` in the sidecar and compile routing rules to `net.routes.set`.
4. Wire the agent's web content and sandbox backends in `internal/app/agent.go`.
5. The `planned` rows in docs/COVERAGE.md, largest first: Files, Internet, Settings, Apps, Devices.
6. Relay and DDNS once the portal relay is live; production root key and the server's popcan.app ID (docs/QUESTIONS.md).
