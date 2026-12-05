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
5. Agent platform: MCP, skills, script host, agent tools, web content API, built-in agent — planned
6. Product surfaces from the Pages stories — server and pages done for Inbox (`internal/inbox`), Stash (`internal/vault`), Wallet (`internal/wallet`), Backups (`internal/backup`), Settings (`internal/admin`, settings, sessions, tokens, looks, export, reset), Overview (`internal/home`: widget sources and the owner's layout), Contacts and Calendar (`internal/contacts`, `internal/calendar`, vCard and iCalendar import); Mail and Numbers show that they need an external integration. Device-side parts wait for the device platform behind interfaces: notifications into the Inbox and replies, device snapshots, contact and calendar sync, Wallet actions; agent-made widgets wait for phase 5. See docs/COVERAGE.md
7. popcan.app link: news, achievements, relay/DDNS client, multi-server join — server join done over pinned TLS 1.3 (`internal/peers`, `peersapi`, `contracts/join`); relay and DDNS wait for the portal's relay; news, achievements and support read from signed `contracts/bundle` documents with rollback refused (`internal/link`, `link/portal`), switchable off, waiting for the production root key and the server's popcan.app ID (docs/QUESTIONS.md)

## Next after the agent branches merge

1. Re-vendor label at 4ab2bc4 or later and regenerate the coverage rows.
2. Switch translations to its `scripts/vendor.sh` with the typed `gen/ts` target at 9e3583a or later; move `web/src/i18n/pending` into new `auth` and `commands` namespaces there; pass kit `labels` from `ui.*` once that namespace exists.
3. Build the Internet page on `netapi` and `trafficapi`.
