# Agent guide

Read [docs/RULES.md](docs/RULES.md) first: the rules of every popcan-app repository, synced from formula. Then [docs/PLAN.md](docs/PLAN.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). [docs/DECISIONS.md](docs/DECISIONS.md) records what was decided and why; [docs/QUESTIONS.md](docs/QUESTIONS.md) lists what the maintainer still has to decide, each with a recommended answer. [docs/COVERAGE.md](docs/COVERAGE.md) maps every screen of the design to a route, an API operation and a status.

Popcan is the single-owner product "an Android phone on your own server": one Go binary (`popcan`) with an SQLite database and a web panel built on the `label` kit. It runs one phone (DECISIONS 135) from the `ghcr.io/popcan-app/device:16` image on the owner's Docker host and drives it only through the device API (never adb, never Frida), and lets AI agents use it through MCP, skills, scripts and widgets. The link to popcan.app (news, achievements, optional DDNS) is light and can be switched off.

Status: see the phase list in [docs/PLAN.md](docs/PLAN.md). Run `make check` before considering a change done.

## Layout

- `cmd/popcan`: the binary, the only composition root (`server`, `sidecar`, `doctor`, `setup-link`, `recover-link`, `openapi`, `openapi-ts`)
- `internal/app`: wiring of `popcan server`
- `internal/api`: the huma server, auth middleware and error mapping; `internal/api/*`: operations per area
- `internal/store`: SQLite, goose migrations, sqlc queries (`db/` is generated)
- `internal/*`: one package per job; each has a `README.md`
- `web/`: the panel (React 19, Vite, Tailwind 4); `web/vendor/label` and `web/vendor/translations` are vendored by `scripts/label.sh` and `scripts/translations.sh`; `web/src/api/api.gen.ts` and `openapi.json` are generated
- `images/popcan`: the Dockerfile of the server and sidecar image
- `scripts/`: `check-fast.sh`, `fuzz.sh` and `siblings-refs.sh` are written by `formula sync`; `fuzz-shard.sh` runs the nightly fuzzing in six shards, each within a fixed total time
- `docs/`: repository documents

Go module `github.com/popcan-app/popcan`; images `ghcr.io/popcan-app/popcan`.

## Commands

- `make check`: the gate (generated code fresh, Go lint/vet/tests/cross/build, TS fmt/lint/types/tests, vendored copies intact, `formula check`)
- `make gen`: sqlc, the OpenAPI document, the TypeScript client and `web/src/i18n/kit.gen.ts`
- `make web`: build the panel into `internal/webui/static` and the chat cards into `internal/cards/static`; `make release` builds the panel and the binary
- `make label`, `make translations`: re-vendor the kit and the strings from the sibling checkouts
- `make agents`: rebuild the skill runner's bundle for tests from a commit of the sibling `agents` checkout (skills run in `ghcr.io/popcan-app/agents`; `go test` needs the `bun` of `mise.toml`)
- `make it`: integration tests against Docker and the device image (Lima VM)

## Rules for this repository

- Untrusted content (SEC-2) is parsed only in `internal/deviceapi` (everything a device sends), `internal/traffic` (proxied traffic, its decoded bodies in `decode` and `sketch`, and what sidecars report about it), `internal/routing` (`ParseWireGuard` and `ParseOpenVPN`, VPN configs and profiles the owner imports), `internal/exits/openvpn` (`parseHello`, the tunnel settings the VPN server pushed, relayed by the helper OpenVPN spawns), `internal/webcontent` (page content from devices' browsers and WebViews), `internal/scripthost/runner` (everything a skill's runner process sends: frames, values, errors, findings), `internal/agent` (model responses), `internal/agentcli/claude` and `internal/agentcli/antigravity` (the output of those CLIs), `internal/agentcli/host` (splitting it into lines, finding the sign-in page) and `internal/agentcli/gateway` (requests from agents' containers), `internal/mcp` (MCP client requests), `internal/agenttools/*` (HTTP responses and the HTML `fetch.Readable` turns into text, search result links, images), `internal/barcode` (`Scan`, codes read from screenshots and stored images), `internal/assets` (`Normalize`, images agents and skills store for widgets and the Wallet, and `Colors`, the dominant colours of app icons from devices), `internal/sharpen` (pictures from apps' image caches, decoded after a size check to find the original of a saved screen crop), `internal/widgetdef` (`Parse`, `ParseBlocks` and the `Blocks` decoder, widget definitions from agents, skills and MCP clients), `internal/vcard`, `internal/ical` and `internal/contentline` (contact and calendar imports and device sync), `internal/vault/csvimport` (password manager CSV), `internal/mailparse`, `internal/mailbox/imap` and `internal/smtpin` (mail from IMAP servers, inbound webhooks and the SMTP receiver), `internal/signals` (message and notification text through `msgscan`, and what agents type, only to recognise addresses), `internal/telephony/*` (telephony provider webhooks and API responses), `internal/voice/sipua` (SIP messages, session descriptions and RTP from providers and SIP phones), `internal/softphone` (WebRTC offers and DTMF from the panel), `internal/calls` (softphone messages from the panel; caller numbers and names are display data only), `internal/backup` (`Extract`, backup archives before a restore), `internal/skills` (`remote_push.go` and `remote_ssh.go`: what the git mirror's server answers), `internal/agentdata` (`Import`, SQLite files the owner uploads), `internal/applive` (SQL statements from agents and skill code, rows read live from apps' databases), `internal/egress` (`ParseConnect`, CONNECT requests from sidecars on the management network), `internal/blocklist` (`Parse` and `Decode`, block lists from their publishers), `internal/link` (popcan.app documents, opened only through `contracts/bundle` against the pinned root), `internal/ddns` (DNS statuses opened through `contracts/dns` against the same root, address echoes, probe requests and ACME answers) and `internal/signin` (`openSealed`, sign-ins a card encrypted in a client; `CleanSite`, the site an agent names), with caps. Widgets from any source are cleaned in `internal/home` before they are shown (definitions checked again in `widgetdef`'s view form); Inbox, Wallet, Contacts and Calendar store text through `internal/textcap`.
- A sign-in value is typed only by `internal/app/signinphone.go` and opened for it only by `internal/signin`; nothing else may call `vault.Part`. Every new place that keeps or hands out what came from the phone (a store, a tool, a REST answer for tokens) goes through `signin.Mask`, and the canary test `TestTheValueIsNowhere` gets that place (DECISIONS 138).
- Devices are reached only through the device API over the sidecar; no package runs adb, Frida or a shell string on a device.
- Environment variables: only `POPCAN_DATA` and `POPCAN_LISTEN`. Every other setting is a definition in `internal/settings` edited in the panel.
- Every UI string comes from `web/vendor/translations`: a new string goes to `popcan-app/translations` first and is re-vendored (`make translations`). `t` takes a `MessageKey`, so a wrong key fails typecheck; keys built from server values go through a typed map or `has`/`tOr`/`tIf`, never a cast. Every kit element gets `{...kitProps.<component>}` first so no English kit default reaches a translated panel.
