# Plan

The living plan of this repository. The workspace `PLAN.md` (with its overrides of 2026-12-05) is the source; this file says what is done here and what is next.

## Goals

Every screen of label's `Pages/*` stories working against a real backend (tracked in `docs/COVERAGE.md`), devices from `device:16` driven only through the device API, parallel agent work on virtual displays, an always-on MITM that decrypts only chosen apps, and an agent platform (MCP, typed TypeScript skills, scripts, widgets, scoped tools).

## Non-goals

Email, SMS, phone numbers and calls (external integrations, TODO), VPN provider sign-ins, Frida, multi-owner use.

## Phases

1. Skeleton: module, `popcan` CLI, config (two env vars), SQLite + goose + sqlc, owner sign-in (password, passkeys, setup and recovery links), API tokens with scopes, settings in the database, huma OpenAPI and the generated TypeScript client, the panel shell on label with routes for every section, translations, the coverage matrix and its test — **done**
2. Devices through the device API: Docker provider, sidecar, protocol client, screen, input, UI tree, apps, files, notifications — in progress
3. Displays, slots and leases — core and API done (`internal/slots`, `slotsapi`); wiring to the fleet's display ops is next
4. Network: MITM with per-app decryption, routes, DNS, VPN exits — server core done (`internal/traffic`: CA and leaves, ClientHello reader, policies with task windows, pinning evidence, flow ring; `internal/network` and `trafficapi`); `internal/mitm` is the transparent proxy the sidecar runs (`SO_ORIGINAL_DST`, splice or terminate, HTTP/1.1 capture, pinning evidence); `internal/routing` and `netapi` hold DNS, WireGuard exits and routing rules. Next: start `mitm` in the sidecar, compile rules to `net.routes.set`, the sidecar DNS resolver and WireGuard exits, and the Internet page once label commits its network components (`RoutingRuleEditor`, `VpnConnectionCard`, `DnsStats`)
5. Agent platform: MCP, skills, script host, agent tools, web content API, built-in agent — core done: `internal/scripthost` (goja + esbuild, limits, describe and test passes), `internal/skills` (go-git repository, function registry, owner review bound to the tree hash, tests with fixtures, example skills), `internal/runs` and `internal/tasks` (bounded run queue, cron and event triggers), `internal/toolbox` and `internal/mcp` (one scoped toolbox, stateless streamable HTTP at `/mcp` with `pc_` bearer tokens), `internal/agent` (stored chats, Anthropic Messages API over net/http, tool loop, consent, daily token budget), `internal/usage`, `internal/agentdata` and `internal/widgets`, and the Skills, Tasks, Agent, Agent data and Usage pages. Limits: devices, web content and the sandbox are consumer-side interfaces answering "unavailable" until the fleet, `internal/webcontent` and a Docker sandbox backend are wired to them in `internal/app/agent.go`; Usage shows tokens, not money (no price table); the Agent page has one provider (Anthropic) and no subscription sign-in, prompt rules or MCP token list (there is no token list endpoint yet); Skills has no remote push, artifacts or draft branches; skill sources are not type-checked on save; the Tasks schedule preview uses the browser time zone while the server schedules in its own
6. Product surfaces from the Pages stories — planned
7. popcan.app link: news, achievements, relay/DDNS client, multi-server join — server join done over pinned TLS 1.3 (`internal/peers`, `peersapi`, `contracts/join`); relay and DDNS wait for the portal's relay
